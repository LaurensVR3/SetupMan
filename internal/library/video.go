package library

// Lap video (spec D-287, D-288): SetupMan drives OBS Studio over its WebSocket server. It starts and
// stops recordings (automatically from leaving the pits, or by the user), asks OBS how far the
// recording is to know the video time of every lap line crossing, and puts lap chapters in the file.
// Everything runs in one goroutine (videoCtl.run); the live loop only hands it a snapshot every tick.
// Nothing here writes to a game folder. Recordings go to SetupMan's own video folder; OBS's own
// recording folder is put back right after the recording started.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/gamekit"
	"setupman/internal/input"
	"setupman/internal/obs"
	"setupman/internal/recycle"
	"setupman/internal/settings"
	"setupman/internal/store"
)

const (
	videoRetry    = 15 * time.Second // try to reach OBS again this often while lap video is enabled
	videoReqWait  = 3 * time.Second  // one OBS request
	videoAnchorN  = 5                // first recording-status readings used to place the video in time
	videoAnchorOK = 150 * time.Millisecond
	// videoDriftN: this many readings in a row that put the first frame elsewhere (OBS dropped frames)
	// move it for the laps that follow; logged once.
	videoDriftN = 5
)

// videoPitStop: auto mode stops a recording after the car was this long in the pits or the menus
// (outside races), or this long after a stage run is over (D-299, was 30 s).
var videoPitStop = 10 * time.Second

// videoPitLane: driving down the pit lane (a drive-through, the way to the box) stops it only after this long
// (cloud review 2026-12-08: some pit lanes take 15 to 30 s)
var videoPitLane = 30 * time.Second

// videoDriftMax: a reading this far off is not dropped or skipped frames, and moves nothing
const videoDriftMax = 10 * time.Second

// videoAnchorFrom: OBS reports a running time that lags about a second until its first frames are written
// (rig 2026-12-08, D-302): readings below this running time (ms) are not used to place the video in time.
var videoAnchorFrom int64 = 2000

// videoConfirm: a recording SetupMan started must be running in OBS within this time (a variable for tests).
var videoConfirm = 10 * time.Second

// VideoStatus is what the pages show about lap video.
type VideoStatus struct {
	Enabled     bool      `json:"enabled"`
	Mode        string    `json:"mode"`
	Connected   bool      `json:"connected"`
	Error       string    `json:"error,omitempty"`
	OBS         string    `json:"obs,omitempty"`
	Format      string    `json:"format,omitempty"`
	Playable    bool      `json:"playable"`              // the browser can play OBS's recording format
	Chapters    bool      `json:"chapters"`              // OBS puts lap chapters in the file (Hybrid MP4, OBS 30.2+)
	SetDir      bool      `json:"setDir"`                // OBS can be told where to record
	TooOld      bool      `json:"tooOld"`                // OBS older than 30: recording works, folder and chapters don't
	Streaming   bool      `json:"streaming"`             // OBS is streaming (recording does not touch the stream)
	Recording   bool      `json:"recording"`             // OBS records right now
	Owned       bool      `json:"owned"`                 // … a recording SetupMan started
	Since       time.Time `json:"since"`                 // when the recording started
	Game        string    `json:"game,omitempty"`        // game the recording belongs to
	Laps        int       `json:"laps"`                  // laps placed in the current recording
	Folder      string    `json:"folder"`                // where SetupMan's recordings go
	FileID      int64     `json:"fileId,omitempty"`      // the current recording's library row
	Warning     string    `json:"warning,omitempty"`     // e.g. a recording format the browser can't play
	Busy        string    `json:"busy,omitempty"`        // what is being done right now
	InputErr    string    `json:"inputError,omitempty"`  // the hotkey cannot be used (another program has it)
	UsedBytes   int64     `json:"usedBytes"`             // the lap videos SetupMan made, on disk
	KeepWarn    string    `json:"keepWarning,omitempty"` // the kept videos need more than the disk limit
	PictureNote string    `json:"pictureNote,omitempty"` // why the last recording shows what OBS shows, not the game only
	ColorNote   string    `json:"colorNote,omitempty"`   // OBS's colour format makes videos many devices can't play (D-299)
	RateNote    string    `json:"rateNote,omitempty"`    // the last recording's data rate is very high (D-299)
	Version     string    `json:"wsVersion,omitempty"`   // obs-websocket version
}

// videoSnap is one live-loop tick of one game, handed to the controller.
type videoSnap struct {
	game      string
	running   bool // the game runs
	session   int64
	kind      string
	live      bool // driving (not paused, not in a menu or replay)
	inPits    bool
	inBox     bool      // in the pit box itself (the pit lane alone stops a recording only after videoPitLane)
	at        time.Time // when the telemetry was read
	lapMs     int       // the game's current lap clock, ms
	lapKnown  bool
	completed int        // laps completed in the session
	stage     bool       // a rally stage: no pits (D-293)
	laps      []videoLap // laps the recorder stored in this tick
}

type videoLap struct {
	id    int64
	ms    int
	start time.Time // wall clock of the lap's start line crossing (zero = unknown)
}

type videoMsg struct {
	snap   *videoSnap
	apply  bool                // settings changed
	record *bool               // the user starts (true) or stops (false) a recording
	obsFix bool                // apply the recommended OBS settings
	test   bool                // connect now (Settings: Test connection)
	toggle bool                // hotkey or controller button: start or stop
	watch  chan *input.Watcher // hand out the input watcher (learning a button)
	fn     func() error        // run on the controller (game-only picture set-up, OBS lists)
	reply  chan error          // for record, obsFix, test and fn
}

// videoCtl is the lap video controller.
type videoCtl struct {
	l    *Library
	in   chan videoMsg
	quit chan chan struct{}

	mu     sync.Mutex
	status VideoStatus

	// owned by the run goroutine
	cfg       settings.Video
	cli       *obs.Client
	ver       obs.Version
	lastTry   time.Time
	cur       *videoRec
	lastOut   time.Time // auto mode: when the car was last out of the pits
	heldFor   int64     // auto mode: stopped by hand in this session: no new start until back in the pits (or the stage run is over)
	heldGame  string    // the game of that session
	startFail time.Time // auto mode: the last start that failed (or a recording OBS ended at once)
	fails     int       // failed starts in a row: the wait before the next try doubles (15 s … 4 min)
	aimed     string    // the window SetupMan's game capture was last pointed at ("" after a reconnect)
	srFailed  bool      // Source Record wrote no file: OBS's recording is used until OBS reconnects or Settings are saved (D-300)
	lostRec   *videoRec // the recording in progress when the connection to OBS broke; picked up again on reconnect
	sessions  map[string]int64
	running   map[string]time.Time   // when each running game was last seen so, also before a session (a recording started by hand, issue #13)
	stages    map[string]*stageWatch // rally stages per game (D-293)
	restoreTo string                 // OBS's own recording folder, to put back once the recording started
	inp       *input.Watcher
	inpKey    string    // hotkey and button the watcher has
	lastPress time.Time // hotkey/button presses closer together than a second count once
	tidyOnce  sync.Once
	tidyCh    chan struct{}
	stopped   chan struct{} // closed when the controller ends
}

// stageWatch follows a rally stage run for auto mode (D-293): a stage has no pits, so the run being
// over (finished, or back in the menus before the start) counts as being back in the pits.
type stageWatch struct {
	completed int
	finished  bool // the run reached the finish; cleared in a menu (not driving) or when a new run's clock runs
}

// idle tells whether no stage run is under way: finished, or in a menu while the clock is not running.
// A pause during a run is not idle: the recording goes on.
func (w *stageWatch) idle(s *videoSnap) bool {
	switch {
	case s.completed > w.completed:
		w.finished = true
	case s.lapMs > 0:
		w.finished = false
	case !s.live && w.finished:
		w.finished = false
		w.completed = s.completed
		return true
	}
	w.completed = s.completed
	return w.finished || (!s.live && s.lapMs == 0)
}

// videoRec is the recording in progress.
type videoRec struct {
	file    store.VideoFile
	owned   bool
	mode    string // recMain (OBS's recording), recSource (Source Record plugin), recScene (OBS's recording of the game-only scene)
	scene   string // recScene: the scene to show again afterwards
	game    string
	started time.Time // when SetupMan saw it start
	anchors int       // recording-status readings used for the time of the first frame
	bestRTT time.Duration
	drift   []time.Duration // readings in a row that put the first frame elsewhere
	// split: a file OBS started by splitting the recording. OBS's running time still counts from the first
	// file, so its readings say nothing about this file's first frame (cloud review 2026-12-08)
	split  bool
	laps   int
	pathAt time.Time // when to look for the file in the video folder
	// confirmed: OBS reported it running (a recording SetupMan just asked for may not be yet)
	confirmed bool
	asked     bool // SetupMan asked OBS to stop it
	// wentOut: the car was driven out of the pits during this recording; only then do the pits and
	// the menus stop it (a recording started by hand in the garage stays on until then)
	wentOut bool
	// auto: auto mode started it (not the user); one that ends without a lap goes to the Recycle Bin (D-312)
	auto bool
}

// videoBinAfter, videoBinTries: an empty recording is moved to the Recycle Bin once OBS has let go of the file
var (
	videoBinAfter = 3 * time.Second
	videoBinTries = 5
	videoToBin    = func(path string) error { return recycle.Move([]string{path}) }
)

func (l *Library) video() *videoCtl {
	l.vidMu.Lock()
	defer l.vidMu.Unlock()
	if l.vid == nil {
		l.vid = &videoCtl{l: l, in: make(chan videoMsg, 64), quit: make(chan chan struct{}), sessions: map[string]int64{}, running: map[string]time.Time{}, stages: map[string]*stageWatch{}, stopped: make(chan struct{})}
		go l.vid.run()
	}
	return l.vid
}

// videoStarted reports whether the controller runs (it starts once lap video is enabled or used).
func (l *Library) videoStarted() bool {
	l.vidMu.Lock()
	defer l.vidMu.Unlock()
	return l.vid != nil
}

// VideoStatus returns the lap video state.
func (l *Library) VideoStatus() VideoStatus {
	v := l.video()
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.status
}

// VideoRecord starts (on) or stops a recording by the user's hand (hotkey, wheel button, web page).
func (l *Library) VideoRecord(on bool) error { return l.video().ask(videoMsg{record: &on}) }

// VideoFixOBS applies the recommended OBS settings (recording format) after the user confirmed.
func (l *Library) VideoFixOBS() error { return l.video().ask(videoMsg{obsFix: true}) }

// VideoTest connects to OBS now and reports why it can't.
func (l *Library) VideoTest() error { return l.video().ask(videoMsg{test: true}) }

func (v *videoCtl) ask(m videoMsg) error {
	m.reply = make(chan error, 1)
	select {
	case v.in <- m:
	case <-time.After(5 * time.Second):
		return errors.New("video telemetry is busy, try again")
	}
	select {
	case err := <-m.reply:
		return err
	case <-time.After(20 * time.Second):
		return errors.New("OBS did not answer in time")
	}
}

// videoApply tells the controller the settings changed.
func (l *Library) videoApply() {
	if !l.Settings().Video.Enabled && !l.videoStarted() {
		return
	}
	select {
	case l.video().in <- videoMsg{apply: true}:
	default:
	}
}

// videoStop stops a recording SetupMan started (SetupMan quits) and ends the controller.
func (l *Library) videoStop() {
	if !l.videoStarted() {
		return
	}
	done := make(chan struct{})
	select {
	case l.video().quit <- done:
		select {
		case <-done:
		case <-time.After(8 * time.Second):
		}
	case <-time.After(2 * time.Second):
	}
}

// videoFeed hands one tick of one game to the controller (from the live loop).
func (l *Library) videoFeed(g game.Game, t game.Telemetry, running bool, at time.Time) {
	if !l.Settings().Video.Enabled && !l.videoStarted() {
		return
	}
	s := &videoSnap{game: g.ID(), running: running, at: at, live: running && t.Live && !t.Off, inPits: inPits(t), inBox: t.InPit,
		lapMs: t.CurrentLapMs, lapKnown: t.CurrentKnown, completed: t.CompletedLaps, stage: t.Stage}
	l.recMu.Lock()
	if r := l.recs[g.ID()]; r != nil {
		s.session, s.kind = r.sessionID, r.kind
		s.laps, r.newLaps = r.newLaps, nil
	}
	l.recMu.Unlock()
	select {
	case l.video().in <- videoMsg{snap: s}:
	default:
		log.Printf("lap video: busy, a tick of %s was skipped", g.ID())
		if len(s.laps) > 0 { // the laps go with the next tick
			l.recMu.Lock()
			if r := l.recs[g.ID()]; r != nil {
				r.newLaps = append(s.laps, r.newLaps...)
			}
			l.recMu.Unlock()
		}
	}
}

// folder is where SetupMan's recordings go.
func (v *videoCtl) folder() string {
	if v.cfg.Folder != "" {
		return v.cfg.Folder
	}
	if d := gamekit.Videos(); d != "" {
		return filepath.Join(d, "SetupMan")
	}
	return filepath.Join(filepath.Dir(v.l.TelemetryDir), "video")
}

func (v *videoCtl) setStatus(fn func(s *VideoStatus)) {
	v.mu.Lock()
	before := v.status
	fn(&v.status)
	changed := before != v.status
	v.mu.Unlock()
	if changed {
		v.l.publish(Event{Type: "video"})
	}
}

func (v *videoCtl) run() {
	defer guard("lap video")
	v.cfg = v.l.Settings().Video
	v.recover()
	v.showConfig()
	if v.cfg.Enabled {
		v.connect(true)
	}
	v.updateInput()
	v.tidy()
	retry := time.NewTicker(videoRetry)
	defer retry.Stop()
	for {
		var events <-chan obs.Event
		var done <-chan struct{}
		if v.cli != nil {
			events, done = v.cli.Events(), v.cli.Done()
		}
		select {
		case m := <-v.in:
			v.handle(m)
		case e, ok := <-events:
			if ok {
				v.event(e)
			}
		case <-done:
			v.lost(v.cli.Err())
		case <-retry.C:
			v.connect(false)
		case reply := <-v.quit:
			if v.cur != nil && v.cur.owned && v.cli != nil {
				v.stop("SetupMan quits")
			}
			v.finishLost("SetupMan quits")
			if v.cli != nil {
				v.cli.Close()
			}
			if v.inp != nil {
				v.inp.Close()
			}
			close(v.stopped)
			close(reply)
			return
		}
	}
}

func (v *videoCtl) showConfig() {
	f := v.folder()
	v.setStatus(func(s *VideoStatus) { s.Enabled, s.Mode, s.Folder = v.cfg.Enabled, v.cfg.Mode, f })
}

func (v *videoCtl) handle(m videoMsg) {
	var err error
	switch {
	case m.apply:
		old := v.cfg
		v.cfg = v.l.Settings().Video
		v.srFailed, v.aimed = false, "" // the user may have fixed what stopped Source Record
		v.showConfig()
		if !v.cfg.Enabled {
			if v.cur != nil && v.cur.owned {
				v.stop("video telemetry disabled")
			}
			v.finishLost("video telemetry disabled")
			v.disconnect("")
		} else if old.Address != v.cfg.Address || old.Password != v.cfg.Password || !old.Enabled {
			v.disconnect("")
			v.connect(true)
		} else if v.cli == nil {
			v.connect(true)
		}
		v.updateInput()
		if old.LimitGB != v.cfg.LimitGB || old.KeepLast != v.cfg.KeepLast || old.KeepPB != v.cfg.KeepPB ||
			old.KeepSessionBest != v.cfg.KeepSessionBest || old.KeepRaces != v.cfg.KeepRaces || !old.Enabled {
			v.tidy()
		}
	case m.test:
		v.disconnect("")
		err = v.connect(true)
	case m.record != nil:
		err = v.userRecord(*m.record)
	case m.obsFix:
		err = v.fixOBS()
	case m.snap != nil:
		v.tick(m.snap)
	case m.toggle:
		if time.Since(v.lastPress) < time.Second {
			break
		}
		v.lastPress = time.Now()
		on := v.cur == nil
		if err := v.userRecord(on); err != nil {
			log.Printf("lap video: start/stop by hotkey or button: %v", err)
		}
	case m.fn != nil:
		err = m.fn()
	case m.watch != nil:
		w, err := v.watcher()
		m.watch <- w
		if err != nil {
			log.Printf("lap video: %v", err)
		}
	}
	if m.reply != nil {
		m.reply <- err
	}
}

// connect reaches OBS when lap video is enabled (now = also right after a failed try).
func (v *videoCtl) connect(now bool) error {
	if !v.cfg.Enabled {
		return errors.New("video telemetry is disabled in Settings")
	}
	if v.cli != nil {
		return nil
	}
	if !now && time.Since(v.lastTry) < videoRetry-time.Second {
		return nil
	}
	v.lastTry = time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	c, err := obs.Dial(ctx, v.cfg.Address, v.cfg.Password)
	if err != nil {
		v.setStatus(func(s *VideoStatus) { s.Connected, s.Error = false, err.Error() })
		return err
	}
	ver, err := c.Version(ctx)
	if err != nil {
		c.Close()
		v.setStatus(func(s *VideoStatus) { s.Connected, s.Error = false, err.Error() })
		return err
	}
	v.cli, v.ver, v.srFailed, v.aimed = c, ver, false, ""
	log.Printf("lap video: connected to OBS %s (obs-websocket %s)", ver.OBS, ver.WebSocket)
	v.refresh(ctx)
	// a recording that is already going: SetupMan's own (it restarted) or the user's
	if st, err := c.RecordStatus(ctx); err == nil && v.cur == nil {
		if lr := v.lostRec; lr != nil { // the connection broke during a recording
			v.lostRec, v.cur = nil, lr
			if lr.mode == recSource || (st.Active && sameRecording(st, lr.file.Zero)) { // Source Record goes on by itself; OBS still records it
				log.Printf("lap video: connected again, recording %d goes on", lr.file.ID)
				v.anchor()
				v.showRec()
				return nil
			}
			v.finish("", "OBS stopped recording while the connection was broken")
			v.cur = nil
		}
		own := v.ownOpenFile()
		if own != nil && own.Mode == recSource {
			// SetupMan restarted during a Source Record recording: stop SetupMan's own filter and close the
			// row; OBS's main recording (if any) is the user's, never SetupMan's
			if _, err := c.Vendor(ctx, "source-record", "record_stop", map[string]any{"source": GameInputName, "filter": srFilter}); err != nil {
				log.Printf("lap video: stopping Source Record after a restart: %v", err)
			}
			v.closeOld(*own)
			own = nil
		}
		if own != nil && st.Active && !sameRecording(st, own.Zero) {
			// OBS records, but not the recording SetupMan lost track of (that one ended): the user's
			v.closeOld(*own)
			own = nil
		}
		switch {
		case st.Active:
			v.attach(ctx, st, own)
		case own != nil:
			v.closeOld(*own) // OBS stopped while SetupMan was not running
		}
	}
	return nil
}

// refresh reads OBS's version, recording format and streaming state for the status.
func (v *videoCtl) refresh(ctx context.Context) {
	if v.cli == nil {
		return
	}
	format, _ := v.cli.RecordFormat(ctx)
	streaming, _ := v.cli.StreamActive(ctx)
	color, _ := v.cli.ProfileParameter(ctx, "Video", "ColorFormat")
	ver := v.ver
	warn := ""
	switch {
	case format != "" && !obs.Playable(format):
		warn = fmt.Sprintf("OBS records in %s, which the browser can't play. Apply the recommended OBS settings to record in MP4.", strings.ToUpper(format))
	case !ver.AtLeast(30, 0):
		warn = "OBS " + ver.OBS + " is older than version 30: SetupMan can't choose the recording folder or add lap chapters. Update OBS for full video telemetry."
	}
	v.setStatus(func(s *VideoStatus) {
		s.Connected, s.Error, s.OBS, s.Version, s.Format = true, "", ver.OBS, ver.WebSocket, format
		s.Playable = obs.Playable(format)
		s.Chapters = ver.Has("CreateRecordChapter") && format == "hybrid_mp4"
		s.SetDir = ver.Has("SetRecordDirectory")
		s.TooOld = !ver.AtLeast(30, 0)
		s.Streaming, s.Warning = streaming, warn
		s.ColorNote = colorNote(color)
	})
}

// colorNote warns about an OBS colour format that phones, tablets and many browsers can't decode
// (D-299; found on the rig: I444 made H.264 "High 4:4:4", which played only on the PC itself).
// NV12 and I420 (8-bit 4:2:0) play everywhere; "" means OBS did not say.
func colorNote(format string) string {
	f := strings.ToUpper(strings.TrimSpace(format))
	switch f {
	case "", "NV12", "I420":
		return ""
	case "I444", "P416":
		return "OBS records in colour format " + f + " (4:4:4). Phones, tablets and many browsers can't play such videos, and two laps side by side may stutter. In OBS: Settings → Advanced → Video → Color Format: NV12. Videos then play everywhere and the files get much smaller."
	case "P010", "I010", "P216":
		return "OBS records in colour format " + f + " (10-bit). Many phones and browsers can't play 10-bit H.264 videos. In OBS: Settings → Advanced → Video → Color Format: NV12, unless you record in HEVC or AV1 on purpose."
	default:
		return "OBS records in colour format " + f + ". For videos every device can play, choose NV12 in OBS: Settings → Advanced → Video → Color Format."
	}
}

// rateNote warns when a recording's data rate is so high that it fills the disk limit quickly and
// struggles over the network (D-299; the rig's first recording was about 237 Mbit/s).
func rateNote(bytes int64, secs float64) string {
	mbit := float64(bytes) * 8 / secs / 1e6
	if mbit < 120 {
		return ""
	}
	return fmt.Sprintf("The last recording used %.0f Mbit/s (%.0f GB per hour). That fills the disk limit quickly and is too much for a phone or another PC over Wi-Fi. "+
		"In OBS: Settings → Output → Recording, choose a lower quality (Simple mode: High Quality, Medium File Size; Advanced mode: CQP or CRF around 20). 40 to 80 Mbit/s is plenty for lap videos.",
		mbit, float64(bytes)/secs*3600/1e9)
}

func (v *videoCtl) disconnect(why string) {
	if v.cli != nil {
		v.cli.Close()
		v.cli = nil
	}
	v.setStatus(func(s *VideoStatus) { s.Connected, s.Error = false, why })
}

// lost: the connection to OBS ended (OBS closed). A recording in progress is finished as far as known.
func (v *videoCtl) lost(err error) {
	v.cli = nil
	msg := "OBS closed the connection"
	if err != nil && !errors.Is(err, obs.ErrClosed) {
		msg = err.Error()
	}
	log.Printf("lap video: %s", msg)
	if v.cur != nil {
		if err == nil { // OBS quits: the recording has ended
			v.finish("", "OBS closed")
		} else { // a broken connection: OBS may still record; decided when it answers again
			v.lostRec, v.cur = v.cur, nil
			v.showRec()
		}
	}
	v.setStatus(func(s *VideoStatus) { s.Connected, s.Error = false, msg })
}

func (v *videoCtl) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), videoReqWait)
}

// tick follows the game: starts and stops recordings in auto mode and places completed laps.
func (v *videoCtl) tick(s *videoSnap) {
	if !v.cfg.Enabled {
		return
	}
	if s.running && v.cli == nil {
		v.connect(false)
	}
	if s.running {
		v.running[s.game] = time.Now()
	} else {
		delete(v.running, s.game)
	}
	if v.cur != nil && v.cli != nil && s.running && (v.cur.game == "" || v.cur.game == s.game) {
		v.anchor() // may find that OBS stopped: then there is no recording any more
		if c := v.cur; c != nil {
			for _, lp := range s.laps {
				v.placeLap(s, lp)
			}
			if c.file.Path == "" && !c.pathAt.IsZero() && time.Now().After(c.pathAt) {
				v.findPath()
			}
		}
	}
	if s.session != 0 {
		v.sessions[s.game] = s.session
		if c := v.cur; c != nil && c.owned && c.game == "" && s.running {
			c.game = s.game // started by hand before the session was known: now it belongs to this game (D-299)
			if c.file.Mode == recScene && v.cli != nil {
				v.aim(s.game) // the game's window wasn't known at the start (issue #13)
			}
		}
	}
	if v.cfg.Mode == settings.VideoManual || v.cli == nil {
		return
	}
	stageIdle := false
	if s.stage {
		w := v.stages[s.game]
		if w == nil {
			w = &stageWatch{completed: s.completed}
			v.stages[s.game] = w
		}
		stageIdle = w.idle(s)
	}
	if s.game == v.heldGame && (!s.running || s.session == 0 || s.session != v.heldFor || stageIdle || (s.live && s.inPits)) {
		v.heldFor, v.heldGame = 0, "" // a stop by hand holds until the car is back in the pits or the session changes
	}
	// auto mode (D-287): from leaving the pits until back in the pits, or the session or game ends;
	// a rally stage from the start line until the run is over (D-293)
	switch {
	case !s.running || s.session == 0:
		if v.cur != nil && v.cur.owned && v.cur.game == s.game {
			v.stop("the session ended")
		}
	case stageIdle:
		if v.cur != nil && v.cur.owned && v.cur.game == s.game && time.Since(v.lastOut) >= videoPitStop {
			v.stop("the stage run is over")
		}
	case !s.live:
		// pause, replay, menus: outside races (recorded through the stops) and stage runs (a pause
		// keeps the run's video going, D-293) the recording stops after a short while (D-299)
		if !s.stage && s.kind != "race" && v.autoStoppable(s.game) && time.Since(v.lastOut) >= videoPitStop {
			v.stop("in the menus")
		}
	case !s.inPits:
		v.lastOut = time.Now()
		if v.cur == nil && v.heldFor == 0 && time.Since(v.startFail) >= v.retryWait() {
			if err := v.start(s.game, s.session); err != nil {
				v.failed() // e.g. a full disk: no new try on every tick (D-13)
				log.Printf("lap video: starting the recording: %v (next try in %v)", err, v.retryWait())
			} else if v.cur != nil {
				v.cur.auto = true
			}
		}
		if v.cur != nil && v.cur.game == s.game {
			v.cur.wentOut = true
		}
	case s.kind != "race" && v.autoStoppable(s.game) && (s.inBox && time.Since(v.lastOut) >= videoPitStop || time.Since(v.lastOut) >= videoPitLane):
		v.stop("back in the pits")
	}
}

// autoStoppable: the recording is SetupMan's own, of this game, and the car has been out on track
// since it started, so the pits or the menus may end it.
func (v *videoCtl) autoStoppable(game string) bool {
	return v.cur != nil && v.cur.owned && v.cur.game == game && v.cur.wentOut
}

// userRecord: the user starts or stops a recording (any mode).
func (v *videoCtl) userRecord(on bool) error {
	if !v.cfg.Enabled {
		return errors.New("video telemetry is disabled in Settings")
	}
	if err := v.connect(true); err != nil {
		return err
	}
	if on {
		v.heldFor, v.heldGame = 0, ""
		if v.cur != nil {
			return nil
		}
		g, sess := v.l.runningSession()
		return v.start(g, sess)
	}
	if v.cur == nil {
		return nil
	}
	if !v.cur.owned {
		return errors.New("this recording was started in OBS: stop it in OBS")
	}
	if g, sess := v.l.runningSession(); sess != 0 && v.cfg.Mode != settings.VideoManual {
		v.heldFor, v.heldGame = sess, g // auto mode must not start again straight away
	}
	v.stop("stopped by the user")
	return nil
}

// runningGame is a game that runs now ("" when none; the first by name when several do).
func (v *videoCtl) runningGame() string {
	best, at := "", time.Time{}
	for id, seen := range v.running {
		// a game hidden while it ran is no longer read: its last reading goes stale (code review 2026-12-13)
		if time.Since(seen) < runningFresh && (seen.After(at) || seen.Equal(at) && id < best) {
			best, at = id, seen
		}
	}
	return best
}

// runningFresh: a game seen running this recently still counts as running (the live check runs every few seconds).
const runningFresh = 15 * time.Second

// runningSession is the game with a session SetupMan records, if any.
func (l *Library) runningSession() (string, int64) {
	l.recMu.Lock()
	defer l.recMu.Unlock()
	ids := make([]string, 0, len(l.recs))
	for id, r := range l.recs {
		if r != nil && r.sessionID != 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return "", 0
	}
	return ids[0], l.recs[ids[0]].sessionID
}

// start begins a recording in SetupMan's video folder.
func (v *videoCtl) start(gameID string, session int64) error {
	// the game whose window is captured: also one running in its menus, before a session (a rally before the stage
	// loads, issue #13). Looked up now: the game's readings wait while OBS is busy below, and would go stale.
	window := gameID
	if window == "" {
		window = v.runningGame()
	}
	ctx, cancel := v.ctx()
	defer cancel()
	dir := v.folder()
	how := v.pictureNow(ctx)
	if how.note != "" {
		log.Printf("lap video: %s", how.note)
	}
	v.setStatus(func(s *VideoStatus) { s.PictureNote = how.note })
	if how.mode == recSource { // the game only, beside whatever OBS records or streams
		if err := os.MkdirAll(dir, 0o755); err != nil {
			v.setStatus(func(s *VideoStatus) { s.Error = "the video folder can't be created: " + err.Error() })
			return err
		}
		if err := v.startSource(gameID, window, session, dir); !errors.Is(err, errSRNoFile) {
			return err
		}
		// Source Record wrote nothing: OBS records instead, and says why (D-300); its wait used up the request time
		cancel()
		ctx, cancel = v.ctx()
		defer cancel()
		how = v.pictureNow(ctx)
		if how.note != "" {
			log.Printf("lap video: %s", how.note)
		}
		v.setStatus(func(s *VideoStatus) { s.PictureNote = how.note })
	}
	st, err := v.cli.RecordStatus(ctx)
	if err != nil {
		return err
	}
	if st.Active { // the user records already: use their recording, never stop it
		v.attach(ctx, st, nil)
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		v.setStatus(func(s *VideoStatus) { s.Error = "the video folder can't be created: " + err.Error() })
		return err
	}
	scene := ""
	if how.mode == recScene {
		v.aim(window)
		if cur, _, err := v.cli.Scenes(ctx); err == nil && cur != GameSceneName {
			if err := v.cli.SetScene(ctx, GameSceneName); err == nil {
				scene = cur
			}
		}
	}
	v.restoreTo = ""
	if v.ver.Has("SetRecordDirectory") {
		if prev, err := v.cli.RecordDirectory(ctx); err == nil && !samePath(prev, dir) {
			if err := v.cli.SetRecordDirectory(ctx, dir); err == nil {
				v.restoreTo = prev
			}
		}
	}
	format, _ := v.cli.RecordFormat(ctx)
	if err := v.cli.StartRecord(ctx); err != nil {
		v.putBackDir()
		if scene != "" {
			v.cli.SetScene(ctx, scene)
		}
		v.setStatus(func(s *VideoStatus) { s.Error = err.Error() })
		return err
	}
	now := time.Now()
	f := store.VideoFile{Game: gameID, SessionID: session, Owned: true, Zero: now, Status: store.VideoRecording, Format: format, OBS: v.ver.OBS, Mode: how.mode, Scene: scene}
	if err := v.l.db.InsertVideoFile(&f); err != nil {
		log.Printf("lap video: %v", err)
	}
	v.cur = &videoRec{file: f, owned: true, mode: how.mode, scene: scene, game: gameID, started: now, pathAt: now.Add(3 * time.Second)}
	what := "no game running"
	if gameID != "" {
		what = fmt.Sprintf("%s, session %d", gameID, session)
	}
	log.Printf("lap video: recording started (%s, folder %s)", what, dir)
	v.anchor()
	v.showRec()
	return nil
}

// sameRecording: OBS's recording is the one whose first frame was at zero (its duration fits).
func sameRecording(st obs.RecordStatus, zero time.Time) bool {
	d := time.Since(zero) - time.Duration(st.DurationMs)*time.Millisecond
	return d > -15*time.Second && d < 15*time.Second
}

// attach follows a recording that was already going (started in OBS, or by SetupMan before a restart).
func (v *videoCtl) attach(ctx context.Context, st obs.RecordStatus, own *store.VideoFile) {
	now := time.Now()
	if own != nil {
		v.cur = &videoRec{file: *own, owned: own.Owned, mode: own.Mode, scene: own.Scene, game: own.Game, started: own.Zero, confirmed: true}
		log.Printf("lap video: continuing recording %d after a restart", own.ID)
	} else {
		g, sess := v.l.runningSession()
		format, _ := v.cli.RecordFormat(ctx)
		f := store.VideoFile{Game: g, SessionID: sess, Zero: now.Add(-time.Duration(st.DurationMs) * time.Millisecond), Status: store.VideoRecording, Format: format, OBS: v.ver.OBS}
		if err := v.l.db.InsertVideoFile(&f); err != nil {
			log.Printf("lap video: %v", err)
		}
		v.cur = &videoRec{file: f, game: g, started: now, confirmed: true}
		log.Printf("lap video: OBS records already (started in OBS): laps are placed in that recording, SetupMan won't stop it")
	}
	v.anchor()
	v.showRec()
}

// ownOpenFile is a recording SetupMan started and did not see finish (it restarted while OBS recorded).
func (v *videoCtl) ownOpenFile() *store.VideoFile {
	fs, err := v.l.db.VideoFilesByStatus(store.VideoRecording)
	if err != nil || len(fs) == 0 {
		return nil
	}
	f := fs[len(fs)-1]
	return &f
}

func (v *videoCtl) showRec() {
	c := v.cur
	v.setStatus(func(s *VideoStatus) {
		if c == nil {
			s.Recording, s.Owned, s.Since, s.Game, s.Laps, s.FileID = false, false, time.Time{}, "", 0, 0
			return
		}
		s.Recording, s.Owned, s.Since, s.Game, s.Laps, s.FileID = true, c.owned, c.started, c.game, c.laps, c.file.ID
		if s.Connected {
			s.Error = "" // a problem shown until it is solved (D-299): recording works again
		}
	})
}

// anchor reads how far the recording is: the time of its first frame is the reading time minus the
// recorded duration. The first readings with a quick answer set it (later on, frames OBS skipped
// would make the duration fall behind the clock).
func (v *videoCtl) anchor() {
	c := v.cur
	if c == nil || v.cli == nil || c.mode == recSource { // Source Record has no status to read
		return
	}
	ctx, cancel := v.ctx()
	defer cancel()
	t0 := time.Now()
	st, err := v.cli.RecordStatus(ctx)
	t1 := time.Now()
	if err != nil {
		return
	}
	if !st.Active {
		if !c.confirmed && c.owned && time.Since(c.started) < videoConfirm {
			return // OBS starts the recording a moment after it answers StartRecord
		}
		v.finish("", "OBS stopped recording")
		return
	}
	c.confirmed = true
	if st.DurationMs < videoAnchorFrom { // the first frames are not written yet: the running time lags
		return
	}
	rtt := t1.Sub(t0)
	zero := t0.Add(rtt / 2).Add(-time.Duration(st.DurationMs) * time.Millisecond)
	switch {
	case c.anchors < videoAnchorN:
		if rtt > videoAnchorOK {
			return
		}
		if c.anchors == 0 || rtt < c.bestRTT {
			c.bestRTT = rtt
			c.file.Zero = zero
			if err := v.l.db.SetVideoZero(c.file.ID, zero); err != nil {
				log.Printf("lap video: %v", err)
			}
		}
		c.anchors++
	case rtt > videoAnchorOK, c.split:
	default:
		d := zero.Sub(c.file.Zero)
		if d > videoDriftMax || d < -videoDriftMax {
			return // far more than dropped frames: not a slip of this recording
		}
		if d <= 250*time.Millisecond && d >= -250*time.Millisecond {
			c.drift = c.drift[:0]
			return
		}
		c.drift = append(c.drift, d)
		if len(c.drift) < videoDriftN {
			return
		}
		// OBS dropped or skipped frames: the laps that follow are placed with the new time (the median)
		ds := append([]time.Duration(nil), c.drift...)
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		move := ds[len(ds)/2]
		c.drift = c.drift[:0]
		c.file.Zero = c.file.Zero.Add(move)
		if err := v.l.db.SetVideoZero(c.file.ID, c.file.Zero); err != nil {
			log.Printf("lap video: %v", err)
		}
		log.Printf("lap video: recording %d is %v off the clock (OBS skipped or dropped frames?): the next laps are placed accordingly", c.file.ID, move.Round(time.Millisecond))
	}
}

// placeLap records where a completed lap is in the recording, and puts a chapter at the new lap.
func (v *videoCtl) placeLap(s *videoSnap, lp videoLap) {
	c := v.cur
	end := lp.start.Add(time.Duration(lp.ms) * time.Millisecond)
	if lp.start.IsZero() {
		end = s.at
		if s.lapKnown && s.lapMs >= 0 && s.lapMs < 60000 {
			end = s.at.Add(-time.Duration(s.lapMs) * time.Millisecond) // the new lap's clock started at the line
		}
	}
	start := end.Add(-time.Duration(lp.ms) * time.Millisecond)
	startMs := start.Sub(c.file.Zero).Milliseconds()
	if startMs < 0 {
		return // the lap began before the recording
	}
	if err := v.l.db.InsertVideoLap(store.VideoLap{LapID: lp.id, FileID: c.file.ID, StartMs: startMs, LapMs: lp.ms}); err != nil {
		log.Printf("lap video: %v", err)
		return
	}
	c.laps++
	v.showRec()
	if c.file.Format == "hybrid_mp4" {
		ctx, cancel := v.ctx()
		name := fmt.Sprintf("Lap %d", s.completed+1)
		if c.mode == recSource {
			v.cli.Vendor(ctx, "source-record", "record_add_chapter", map[string]any{"source": GameInputName, "filter": srFilter, "chapter_name": name})
		} else if v.ver.Has("CreateRecordChapter") {
			_ = v.cli.RecordChapter(ctx, name)
		}
		cancel()
	}
}

// stop ends a recording SetupMan started.
func (v *videoCtl) stop(why string) {
	if v.cur == nil || !v.cur.owned || v.cli == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v.cur.asked = true
	if v.cur.mode == recSource {
		v.stopSource(ctx, why)
		return
	}
	path, err := v.cli.StopRecord(ctx)
	if err != nil {
		log.Printf("lap video: stopping the recording: %v", err)
	}
	v.finish(path, why)
}

// failed notes a start that did not work; auto mode waits longer after each one in a row.
func (v *videoCtl) failed() {
	v.startFail = time.Now()
	v.fails++
}

// retryWait is how long auto mode waits after a failed start.
func (v *videoCtl) retryWait() time.Duration {
	if v.fails == 0 {
		return 0
	}
	return videoRetry << min(v.fails-1, 4)
}

// finishLost closes a recording whose connection broke and never came back.
func (v *videoCtl) finishLost(why string) {
	if v.lostRec != nil && v.cur == nil {
		v.cur, v.lostRec = v.lostRec, nil
		v.finish("", why)
	}
}

// finish records a recording as ended.
func (v *videoCtl) finish(path, why string) { v.end(path, why, true) }

// end records the recording in progress as ended; final = it really stopped (not an OBS file split,
// after which it goes on in a new file: no scene switch, folder change or tidying then).
func (v *videoCtl) end(path, why string, final bool) {
	c := v.cur
	if c == nil {
		return
	}
	v.cur = nil
	if path == "" {
		path = c.file.Path
	}
	if path == "" && c.owned {
		path = v.fileOf(c.mode, c.started, "")
	}
	status, size := store.VideoDone, int64(0)
	if path != "" {
		if fi, err := os.Stat(path); err == nil {
			size = fi.Size()
		} else if v.cli != nil {
			status = store.VideoMissing // OBS may be on another PC: the file is not here
		}
	} else {
		status = store.VideoMissing
	}
	if err := v.l.db.FinishVideoFile(c.file.ID, path, time.Now(), status, size); err != nil {
		log.Printf("lap video: %v", err)
	}
	log.Printf("lap video: recording %d ended (%s): %d laps, %s", c.file.ID, why, c.laps, path)
	// only for SetupMan's own recordings: of one it attached to, the start is not known (cloud review 2026-12-08)
	if secs := time.Since(c.started).Seconds(); c.owned && size > 0 && secs >= 30 {
		v.setStatus(func(s *VideoStatus) { s.RateNote = rateNote(size, secs) })
	}
	if final && c.owned && c.mode != recSource {
		switch {
		case !c.asked && (!c.confirmed || time.Since(c.started) < videoConfirm):
			v.failed() // OBS accepted the start but could not record (full disk, encoder, folder)
		case time.Since(c.started) > time.Minute:
			v.fails = 0
		}
	}
	if final {
		v.putBackDir()
		v.sceneBack(c)
	}
	// started by auto mode and not a single lap in it (a results screen or a menu that still runs the car, a
	// restart before the start): nothing to watch in SetupMan, so it doesn't fill the disk (D-312)
	if final && c.auto && c.owned && c.laps == 0 && status == store.VideoDone && path != "" {
		go v.l.binEmptyVideo(c.file.ID, path)
	}
	v.showRec()
	v.l.publish(Event{Type: "video-file"})
	if final {
		v.tidy()
	}
}

// binEmptyVideo moves a recording without laps to the Recycle Bin, once OBS has closed the file (D-312).
func (l *Library) binEmptyVideo(id int64, path string) {
	defer guard("lap video: empty recording")
	var err error
	for i := 0; i < videoBinTries; i++ {
		time.Sleep(videoBinAfter)
		if err = videoToBin(path); err == nil {
			break
		}
	}
	if err != nil {
		log.Printf("lap video: %s has no lap, but could not go to the Recycle Bin: %v", path, err)
		return
	}
	if err := l.db.SetVideoStatus(id, store.VideoDeleted, 0); err != nil {
		log.Printf("lap video: %v", err)
	}
	log.Printf("lap video: %s had no lap: moved to the Recycle Bin", path)
	l.publish(Event{Type: "video-file"})
}

// tidy applies the keep rules and the disk limit in the background (a cut can take a while).
func (v *videoCtl) tidy() {
	v.tidyOnce.Do(func() {
		v.tidyCh = make(chan struct{}, 1)
		go v.tidyLoop()
	})
	select {
	case v.tidyCh <- struct{}{}:
	default:
	}
}

func (v *videoCtl) tidyLoop() {
	defer guard("lap video keep rules")
	for {
		select {
		case <-v.stopped:
			return
		case <-v.tidyCh:
		}
		cfg := v.l.Settings().Video
		if !cfg.Enabled || v.l.db == nil {
			continue
		}
		r := v.l.videoTidy(cfg, v.stopped)
		if r.removed > 0 || r.clips > 0 {
			log.Printf("lap video: disk limit: %d recordings removed (%s), %d clips of kept laps made; %s in use", r.removed, sizeText(r.freed), r.clips, sizeText(r.used))
			v.l.publish(Event{Type: "video-file"})
		}
		v.setStatus(func(s *VideoStatus) { s.UsedBytes, s.KeepWarn = r.used, r.warn })
	}
}

// putBackDir gives OBS its own recording folder back.
func (v *videoCtl) putBackDir() {
	if v.restoreTo == "" || v.cli == nil {
		return
	}
	ctx, cancel := v.ctx()
	defer cancel()
	if err := v.cli.SetRecordDirectory(ctx, v.restoreTo); err != nil {
		log.Printf("lap video: putting OBS's recording folder back: %v", err)
		return
	}
	v.restoreTo = ""
}

// findPath looks up the file of the recording in progress (OBS names it only when it stops).
func (v *videoCtl) findPath() {
	c := v.cur
	c.pathAt = time.Time{}
	if !c.owned {
		return
	}
	if p := v.fileOf(c.mode, c.started, ""); p != "" {
		c.file.Path = p
		if err := v.l.db.SetVideoPath(c.file.ID, p); err != nil {
			log.Printf("lap video: %v", err)
		}
	}
}

// event handles what OBS reports by itself.
func (v *videoCtl) event(e obs.Event) {
	if st, ok := obs.ParseRecordState(e); ok {
		switch st.State {
		case obs.StateStarted:
			v.putBackDir() // the file is open: OBS's own recordings go to its own folder again
			if v.cur != nil {
				v.cur.confirmed = true
			} else if v.cfg.Enabled {
				ctx, cancel := v.ctx()
				if rs, err := v.cli.RecordStatus(ctx); err == nil {
					v.attach(ctx, rs, nil) // started in OBS by the user
				}
				cancel()
			}
		case obs.StateStopped:
			if v.cur != nil && v.cur.mode != recSource {
				v.finish(st.Path, "stopped in OBS")
			}
		case obs.StatePaused:
			log.Printf("lap video: the recording was paused in OBS: laps after the pause will be placed too late")
		}
		return
	}
	if p, ok := obs.ParseRecordFile(e); ok && v.cur != nil && v.cur.mode != recSource {
		// OBS split the recording: the laps from here on are in a new file that starts now
		old := v.cur
		prev := old.file.Path
		if prev == "" || samePath(prev, p) { // not looked up yet: the newest other video next to the new file
			prev = recordingFile(filepath.Dir(p), old.started, "", p)
		}
		v.end(prev, "OBS split the file", false)
		f := store.VideoFile{Game: old.game, SessionID: old.file.SessionID, Owned: old.owned, Zero: time.Now(), Path: p, Status: store.VideoRecording,
			Format: old.file.Format, OBS: v.ver.OBS, Mode: old.mode, Scene: old.scene}
		if err := v.l.db.InsertVideoFile(&f); err == nil {
			v.cur = &videoRec{file: f, owned: old.owned, mode: old.mode, scene: old.scene, game: old.game, started: time.Now(), anchors: videoAnchorN, confirmed: true, split: true}
		}
		v.showRec()
		return
	}
	if on, ok := obs.ParseStreamActive(e); ok {
		v.setStatus(func(s *VideoStatus) { s.Streaming = on })
		if on && v.cur != nil && v.cur.mode == recScene {
			// viewers must see the usual scene: the rest of this recording shows what the stream shows
			v.sceneBack(v.cur)
			log.Printf("lap video: streaming started: the usual scene is shown again (the recording goes on with it)")
		}
		return
	}
	if e.Type == "ExitStarted" {
		v.lost(nil)
	}
}

// fixOBS sets OBS's recording format to one the browser plays (only after the user confirmed).
func (v *videoCtl) fixOBS() error {
	if err := v.connect(true); err != nil {
		return err
	}
	if v.cur != nil {
		return errors.New("OBS is recording: stop the recording first")
	}
	ctx, cancel := v.ctx()
	defer cancel()
	format := "mp4"
	switch {
	case v.ver.AtLeast(30, 2):
		format = "hybrid_mp4"
	case v.ver.AtLeast(30, 0):
		format = "fragmented_mp4"
	}
	mode, err := v.cli.ProfileParameter(ctx, "Output", "Mode")
	if err != nil {
		return err
	}
	cat := "SimpleOutput"
	if strings.EqualFold(mode, "Advanced") {
		cat = "AdvOut"
	}
	key := "RecFormat2"
	if !v.ver.AtLeast(30, 0) {
		key = "RecFormat"
	}
	if err := v.cli.SetProfileParameter(ctx, cat, key, format); err != nil {
		return err
	}
	log.Printf("lap video: OBS recording format set to %s (%s)", format, cat)
	v.refresh(ctx)
	return nil
}

// recover finishes recordings left open when SetupMan stopped unexpectedly; the connection picks up
// one OBS still records.
func (v *videoCtl) recover() {
	if v.l.db == nil {
		return
	}
	fs, err := v.l.db.VideoFilesByStatus(store.VideoRecording)
	if err != nil {
		return
	}
	for i, f := range fs {
		if i == len(fs)-1 && time.Since(f.Zero) < 12*time.Hour {
			continue // may still be recording: decided once OBS answers (attach or below)
		}
		v.closeOld(f)
	}
}

// closeOld marks a recording SetupMan lost track of as done (when its file is found) or missing.
func (v *videoCtl) closeOld(f store.VideoFile) {
	p := f.Path
	if p == "" && f.Owned {
		p = v.fileOf(f.Mode, f.Zero, "")
	}
	status, size := store.VideoMissing, int64(0)
	if fi, err := os.Stat(p); p != "" && err == nil {
		status, size = store.VideoDone, fi.Size()
	}
	_ = v.l.db.FinishVideoFile(f.ID, p, f.Zero, status, size)
}

// recordingFile finds the file of a recording SetupMan started at started: the video file in dir that was
// created then (within a few seconds), closest to it; with a prefix only files named so (Source Record's
// "SetupMan …" names). A file another recorder writes in the same folder was created at another time,
// so it is never taken for SetupMan's (only SetupMan's own files may be deleted, D-290).
func recordingFile(dir string, started time.Time, prefix, not string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, bestD := "", time.Duration(-1)
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() || !videoExts[strings.ToLower(filepath.Ext(e.Name()))] || !strings.HasPrefix(e.Name(), prefix) || (not != "" && samePath(p, not)) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		d := createdAt(fi).Sub(started)
		if d < -3*time.Second || d > 20*time.Second {
			continue
		}
		if d < 0 {
			d = -d
		}
		if bestD < 0 || d < bestD {
			best, bestD = p, d
		}
	}
	return best
}

// fileOf finds the file of a recording SetupMan made (see recordingFile).
func (v *videoCtl) fileOf(mode string, started time.Time, not string) string {
	prefix := ""
	if mode == recSource {
		prefix = "SetupMan "
	}
	return recordingFile(v.folder(), started, prefix, not)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// LapVideo is where a lap can be watched (for the lap analysis page).
type LapVideo struct {
	LapID   int64  `json:"lapId"`
	FileID  int64  `json:"fileId"`
	StartMs int64  `json:"startMs"` // video time of the lap's start line crossing, the user's delay included
	LapMs   int    `json:"lapMs"`
	Starred bool   `json:"starred"`
	DelayMs int    `json:"delayMs"` // the file's own sync correction (already in StartMs)
	Sync    string `json:"sync"`    // how it was found: "" not yet, "auto", "hand", "none" (D-306)
	Ready   bool   `json:"ready"`   // the recording is finished and can be played
	Format  string `json:"format"`
}

// LapVideos returns the video of each lap that has one (lap ids from the laps table).
func (l *Library) LapVideos(lapIDs []int64) (map[int64]LapVideo, error) {
	out := map[int64]LapVideo{}
	if l.db == nil {
		return out, nil
	}
	vs, err := l.db.VideosOfLaps(lapIDs)
	if err != nil {
		return nil, err
	}
	delay := l.Settings().Video.DelayMs
	for id, v := range vs {
		d := delay
		if v.File.Kind == "pack" {
			d = 0 // the sender's correction is in the pack's lap start already
		}
		out[id] = LapVideo{LapID: id, FileID: v.FileID, StartMs: v.StartMs + int64(d+v.File.Delay), LapMs: v.LapMs, Starred: v.Starred,
			DelayMs: v.File.Delay, Sync: v.File.Sync, Ready: v.File.Status == store.VideoDone && v.File.Path != "", Format: v.File.Format}
	}
	return out, nil
}

// VideoPath returns the file of a finished recording, to be played.
func (l *Library) VideoPath(fileID int64) (string, error) {
	if l.db == nil {
		return "", os.ErrNotExist
	}
	f, err := l.db.VideoFile(fileID)
	if err != nil || f.Status != store.VideoDone || f.Path == "" {
		return "", os.ErrNotExist
	}
	return f.Path, nil
}

// StarLapVideo keeps a lap's video for good (or no longer).
func (l *Library) StarLapVideo(lapID int64, on bool) error {
	if l.db == nil {
		return os.ErrNotExist
	}
	return l.db.StarVideoLap(lapID, on)
}

// SetVideoDelay stores the sync correction of one recording (ms, + = the picture comes later) and how it was found:
// "auto" from the game's lap timer on the picture, "hand" by the user, "none" the lap timer was not found (D-306).
func (l *Library) SetVideoDelay(fileID int64, ms int, how string) error {
	if l.db == nil {
		return os.ErrNotExist
	}
	if ms < -5000 || ms > 5000 {
		return errors.New("the correction must be between -5000 and 5000 ms")
	}
	switch how {
	case "auto", "hand", "none":
	default:
		return errors.New("unknown way of syncing")
	}
	return l.db.SetVideoDelay(fileID, ms, how)
}

// watcher returns the hotkey and controller watcher, started when first needed.
func (v *videoCtl) watcher() (*input.Watcher, error) {
	if v.inp != nil {
		return v.inp, nil
	}
	w, err := input.Start(func(string) {
		select {
		case v.in <- videoMsg{toggle: true}:
		default:
		}
	})
	if err != nil {
		return nil, err
	}
	v.inp = w
	return w, nil
}

// updateInput gives the watcher the hotkey and button from the settings (none while lap video is disabled).
func (v *videoCtl) updateInput() {
	hot, btn := "", (*input.Button)(nil)
	if v.cfg.Enabled {
		hot = v.cfg.Hotkey
		if b := v.cfg.Button; b != nil {
			btn = &input.Button{Device: b.Device, ID: b.ID, Button: b.Button}
		}
	}
	key := hot
	if btn != nil {
		key += fmt.Sprintf("|%s|%d", btn.ID, btn.Button)
	}
	if key == v.inpKey {
		return
	}
	v.inpKey = key
	if key == "" && v.inp == nil {
		v.setStatus(func(s *VideoStatus) { s.InputErr = "" })
		return
	}
	w, err := v.watcher()
	if err != nil {
		v.setStatus(func(s *VideoStatus) { s.InputErr = err.Error() })
		return
	}
	msg := ""
	if err := w.SetHotkey(hot); err != nil {
		msg = err.Error()
	}
	w.SetButton(btn)
	v.setStatus(func(s *VideoStatus) { s.InputErr = msg })
}

// VideoLearn waits for the next button pressed on a wheel, button box or gamepad (Settings: learn).
func (l *Library) VideoLearn(timeout time.Duration) (input.Button, error) {
	ch := make(chan *input.Watcher, 1)
	select {
	case l.video().in <- videoMsg{watch: ch}:
	case <-time.After(5 * time.Second):
		return input.Button{}, errors.New("video telemetry is busy, try again")
	}
	w := <-ch
	if w == nil {
		return input.Button{}, input.ErrUnsupported
	}
	return w.Learn(timeout)
}
