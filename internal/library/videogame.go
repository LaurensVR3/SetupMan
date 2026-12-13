package library

// Game-only picture for lap video (spec D-288 Q-VID5, D-292, D-301). Settings → Telemetry → Video → Set up adds
// SetupMan's own scene "SetupMan game only" to OBS with its own window capture "SetupMan game", which
// SetupMan points at the running game before each recording. Then, in this order:
//   - the Source Record plugin records that capture by itself, beside whatever OBS records or streams
//     (SetupMan's filter "SetupMan video" on the capture, started and stopped over obs-websocket);
//   - without the plugin, OBS's own recording while SetupMan shows its scene, and the usual scene again
//     afterwards, but only when OBS is not streaming (viewers would see the switch); if streaming starts,
//     the usual scene comes back.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/gamekit"
	"setupman/internal/obs"
	"setupman/internal/settings"
	"setupman/internal/store"
)

const (
	recMain   = ""       // OBS's own recording of what it shows
	recSource = "source" // the Source Record plugin, game source only
	recScene  = "scene"  // OBS's own recording, of the game-only scene

	srFilter = "SetupMan video"
	srKind   = "source_record_filter"
	srName   = "SetupMan %CCYY-%MM-%DD %hh-%mm-%ss" // file names (OBS's date codes)
)

type picture struct {
	mode string
	note string // why the game-only picture is not used ("" = it is, or was not asked for)
}

// pictureNow decides how the next recording is made.
func (v *videoCtl) pictureNow(ctx context.Context) picture {
	if v.cfg.Picture != settings.PictureGame {
		return picture{mode: recMain}
	}
	failNote := ""
	if ok, _ := v.cli.FilterExists(ctx, GameInputName, srFilter); ok {
		if !v.srFailed {
			return picture{mode: recSource}
		}
		failNote = srFailNote
	}
	if v.hasGameScene(ctx) {
		if streaming, _ := v.cli.StreamActive(ctx); !streaming {
			return picture{recScene, failNote}
		}
		return picture{recMain, "OBS is streaming, so SetupMan does not switch to the game-only scene: this recording shows what the stream shows. With the free Source Record plugin in OBS, the game is recorded by itself also while you stream."}
	}
	if failNote != "" {
		return picture{recMain, failNote}
	}
	return picture{recMain, "Game only is not set up yet (Settings → Telemetry → Video → Set up): this recording shows what OBS shows."}
}

// hasGameScene: SetupMan's game-only scene is in OBS.
func (v *videoCtl) hasGameScene(ctx context.Context) bool {
	_, scenes, err := v.cli.Scenes(ctx)
	if err != nil {
		return false
	}
	for _, s := range scenes {
		if s == GameSceneName {
			return true
		}
	}
	return false
}

// srFailNote explains why a recording does not use Source Record after it wrote no file (D-300).
const srFailNote = "OBS's Source Record plugin did not write a video file of the game, so this recording shows what OBS shows. " +
	"OBS's log (Help → Log Files) names the cause, often an encoder that can't take the game's picture size. " +
	"SetupMan tries Source Record again when OBS is restarted or Settings are saved."

// srWait: how long Source Record has to create its file after it said it started (a variable for tests).
var srWait = 5 * time.Second

// srMaxSide: the widest picture H.264 encoders take (NVENC and AMD stop at 4096 px). HEVC takes 8192 px.
const srMaxSide = 4096

// gameWindow finds a running game's window (a variable for tests).
var gameWindow = gamekit.MainWindow

// obsWindow is a window as OBS's window capture names it: title:class:program, with ":" and "#" coded.
func obsWindow(w gamekit.Window) string {
	r := strings.NewReplacer("#", "#22", ":", "#3A")
	return r.Replace(w.Title) + ":" + r.Replace(w.Class) + ":" + r.Replace(w.Exe)
}

// aim points SetupMan's game capture at the running game's window (D-301) and returns the window's size
// (0 × 0 when no game window is open: the capture stays where it was).
func (v *videoCtl) aim(gameID string) (int, int) {
	if gameID == "" { // started by hand in the game's menus, before a session (a rally before the stage loads, issue #13)
		gameID = v.runningGame()
	}
	if v.l.NoLive || gameID == "" {
		return 0, 0
	}
	ctx, cancel := v.ctx() // its own request time: waiting for the picture takes up to 2 s
	defer cancel()
	p, ok := v.l.game(gameID).(game.Programs)
	if !ok {
		return 0, 0
	}
	win, ok := gameWindow(p.Programs()...)
	if !ok {
		return 0, 0
	}
	target := obsWindow(win)
	if target == v.aimed {
		return win.W, win.H
	}
	// priority 2: the window of that program, also when its title changes
	if err := v.cli.SetInputSettings(ctx, GameInputName, map[string]any{"window": target, "priority": 2, "method": 2}); err != nil {
		log.Printf("lap video: pointing SetupMan's game capture at %s: %v", win.Exe, err)
		return win.W, win.H
	}
	v.aimed = target
	log.Printf("lap video: SetupMan's game capture shows %s (%d × %d)", win.Exe, win.W, win.H)
	// the game's sound, from the same program (not there before the user set it up again)
	if err := v.cli.SetInputSettings(ctx, GameSoundName, map[string]any{"window": target, "priority": 2}); err != nil && !obs.NotFound(err) {
		log.Printf("lap video: pointing SetupMan's game sound at %s: %v", win.Exe, err)
	}
	// the capture starts again: give OBS a moment to show the picture before recording it
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		if w, _, err := v.cli.SourceSize(ctx, GameInputName); err != nil || w > 0 {
			break
		}
	}
	return win.W, win.H
}

// fitInside is the size a w × h picture is scaled down to so it fits in bw × bh (both even, the shape
// kept); ok false when it fits already or a size is unknown.
func fitInside(w, h, bw, bh int) (int, int, bool) {
	if w <= 0 || h <= 0 || bw <= 0 || bh <= 0 || (w <= bw && h <= bh) {
		return 0, 0, false
	}
	r := min(float64(bw)/float64(w), float64(bh)/float64(h))
	even := func(x float64) int { return max(2, int(x/2+0.5)*2) }
	return min(even(float64(w)*r), bw-bw%2), min(even(float64(h)*r), bh-bh%2), true
}

// srEncoder picks Source Record's video encoder from the one OBS records with (D-302): the same make of
// hardware; HEVC when the game's picture is wider or taller than H.264 takes (a 5120 × 1440 screen), so
// it is recorded at full size. scale: no HEVC encoder is known, so the picture must be made smaller.
// Scaling inside Source Record does not help NVENC H.264 (rig 2026-12-08: it still refused 2560 × 720).
func srEncoder(obsEnc string, w, h int) (enc string, scale bool) {
	big := w > srMaxSide || h > srMaxSide
	e := strings.ToLower(obsEnc)
	switch {
	case strings.Contains(e, "nvenc"):
		if big {
			return "nvenc_hevc", false
		}
		return "nvenc", false
	case strings.Contains(e, "amf") || strings.Contains(e, "amd"):
		if big {
			return "amd_hevc", false
		}
		return "amd", false
	case strings.Contains(e, "qsv"):
		if big { // OBS's own id: Source Record passes it on; HEVC is in far more Intel graphics than AV1 (cloud review 2026-12-08)
			return "obs_qsv11_hevc", false
		}
		return "qsv", false
	}
	return "x264", big
}

// srSettings are all settings of SetupMan's Source Record filter for the next recording: the folder and
// format follow SetupMan's settings, the encoder the game's picture size; a keyframe every second so
// Lap analysis can jump in the video quickly (D-299, D-302).
func (v *videoCtl) srSettings(ctx context.Context, dir string, w, h int) map[string]any {
	format := "fragmented_mp4"
	if v.ver.AtLeast(30, 2) {
		format = "hybrid_mp4"
	}
	if w <= 0 || h <= 0 {
		w, h, _ = v.cli.SourceSize(ctx, GameInputName)
	}
	obsEnc, _ := v.cli.RecordEncoder(ctx)
	enc, scale := srEncoder(obsEnc, w, h)
	set := map[string]any{"path": dir, "rec_format": format, "filename_formatting": srName, "record_mode": 0,
		"split_file": false, "record_max_seconds": 0, "remove_after_record": false,
		"encoder": enc, "keyint_sec": 1, "bitrate": min(25000, max(8000, w*h/400))}
	// the sound of OBS's mixer track 1, the mix you stream (owner's choice Q-VID10, D-307). Taken straight from one source
	// (SetupMan's game sound capture, or the game capture's own) Source Record recorded silence on the rig, although
	// that capture heard the game: the OBS forum reports the same; recording a mixer track works.
	set["different_audio"], set["audio_track"], set["audio_source"] = true, 1, ""
	if scale {
		bw, bh, err := v.cli.Output(ctx)
		if err != nil || bw <= 0 || bh <= 0 {
			bw, bh = srMaxSide, srMaxSide
		}
		if sw, sh, ok := fitInside(w, h, min(bw, srMaxSide), min(bh, srMaxSide)); ok {
			set["scale"], set["resolution"], set["width"], set["height"] = true, fmt.Sprintf("%dx%d", sw, sh), sw, sh
			set["bitrate"] = min(25000, max(8000, sw*sh/400))
			w, h = sw, sh
		}
	}
	log.Printf("lap video: Source Record records the game at %d × %d with %s (OBS records with %q)", w, h, enc, obsEnc)
	return set
}

// inputThere: OBS has a source of that name.
func (v *videoCtl) inputThere(ctx context.Context, name string) bool {
	inputs, err := v.cli.Inputs(ctx)
	if err != nil {
		return false
	}
	for _, in := range inputs {
		if in.Name == name {
			return true
		}
	}
	return false
}

// canSound: OBS can capture one program's sound (Application Audio Capture, OBS 28 and later on Windows).
func (v *videoCtl) canSound(ctx context.Context) bool {
	kinds, err := v.cli.InputKinds(ctx)
	if err != nil {
		return false
	}
	for _, k := range kinds {
		if k == appAudioKind {
			return true
		}
	}
	return false
}

// errSRNoFile: Source Record started without writing a file; the recording is made by OBS instead.
var errSRNoFile = errors.New("Source Record wrote no file")

// startSource starts the Source Record filter on SetupMan's game capture.
func (v *videoCtl) startSource(gameID string, session int64, dir string) error {
	w, h := v.aim(gameID)
	ctx, cancel := v.ctx()
	defer cancel()
	set := v.srSettings(ctx, dir, w, h)
	if err := v.cli.ReplaceFilterSettings(ctx, GameInputName, srFilter, set); err != nil {
		v.setStatus(func(s *VideoStatus) { s.Error = "Source Record: " + err.Error() })
		return err
	}
	t0 := time.Now()
	_, err := v.cli.Vendor(ctx, "source-record", "record_start", map[string]any{"source": GameInputName, "filter": srFilter})
	t1 := time.Now()
	if err != nil {
		v.setStatus(func(s *VideoStatus) { s.Error = "Source Record: " + err.Error() })
		return err
	}
	// Source Record reports no recorded duration: the first frame is about when it answered
	zero := t0.Add(t1.Sub(t0) / 2)
	// It also says "started" when its encoder failed and nothing records (D-300): only its file shows it does.
	path := ""
	for end := t1.Add(srWait); ; {
		if path = v.fileOf(recSource, zero, ""); path != "" || time.Now().After(end) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if path == "" {
		sctx, scancel := v.ctx() // the wait used up the first request's time
		defer scancel()
		if _, err := v.cli.Vendor(sctx, "source-record", "record_stop", map[string]any{"source": GameInputName, "filter": srFilter}); err != nil {
			log.Printf("lap video: stopping Source Record: %v", err)
		}
		v.srFailed = true
		log.Printf("lap video: Source Record said it started but wrote no file in %s within %s (OBS's log names the cause); using OBS's recording", dir, srWait)
		return errSRNoFile
	}
	// Source Record opens its file when its first frame goes out, often 0.2 s after it answered (rig
	// 2026-12-08): the file's creation time is closer to the first frame (D-305).
	if fi, err := os.Stat(path); err == nil {
		if c := createdAt(fi); c.After(t0) && c.Before(t1.Add(srWait)) {
			zero = c
		}
	}
	f := store.VideoFile{Game: gameID, SessionID: session, Owned: true, Zero: zero, Status: store.VideoRecording, Format: set["rec_format"].(string), OBS: v.ver.OBS, Mode: recSource, Path: path}
	if err := v.l.db.InsertVideoFile(&f); err != nil {
		log.Printf("lap video: %v", err)
	}
	v.cur = &videoRec{file: f, owned: true, mode: recSource, game: gameID, started: zero, anchors: videoAnchorN, pathAt: t1.Add(3 * time.Second), confirmed: true}
	log.Printf("lap video: recording the game only (Source Record, folder %s)", dir)
	v.showRec()
	return nil
}

// stopSource stops the Source Record filter; the file is the newest in the video folder.
func (v *videoCtl) stopSource(ctx context.Context, why string) {
	if _, err := v.cli.Vendor(ctx, "source-record", "record_stop", map[string]any{"source": GameInputName, "filter": srFilter}); err != nil {
		log.Printf("lap video: stopping Source Record: %v", err)
	}
	path := v.cur.file.Path
	if path == "" {
		path = v.fileOf(recSource, v.cur.started, "")
	}
	v.finish(path, why)
}

// sceneBack shows the scene that was shown before a game-only recording (unless the user switched since).
func (v *videoCtl) sceneBack(c *videoRec) {
	if c == nil || c.scene == "" || v.cli == nil {
		return
	}
	ctx, cancel := v.ctx()
	defer cancel()
	if cur, _, err := v.cli.Scenes(ctx); err == nil && cur == GameSceneName {
		if err := v.cli.SetScene(ctx, c.scene); err != nil {
			log.Printf("lap video: showing scene %q again: %v", c.scene, err)
		}
	}
	c.scene = ""
}

// GameSceneName is SetupMan's game-only scene in OBS, GameInputName the game capture in it (D-299, D-301).
const (
	GameSceneName = "SetupMan game only"
	GameInputName = "SetupMan game"
	// GameSoundName: SetupMan's capture of the game's own sound (OBS's Application Audio Capture), recorded by Source
	// Record: it records nothing of the sound a window capture passes on (silent files, rig 2026-12-08, D-305)
	GameSoundName = "SetupMan game sound"
	appAudioKind  = "wasapi_process_output_capture"
)

// VideoGameSetup says how far game-only recording is set up in OBS, for Settings.
type VideoGameSetup struct {
	SourceRecord bool `json:"sourceRecord"` // the Source Record plugin is installed
	Scene        bool `json:"scene"`        // SetupMan's scene with its game capture is there
	Filter       bool `json:"filter"`       // the game capture has SetupMan's Source Record filter
	Sound        bool `json:"sound"`        // SetupMan's capture of the game's sound is there (or OBS cannot make one)
	Ready        bool `json:"ready"`        // everything SetupMan can set up is there
}

// gameSetup reads the state of SetupMan's game-only scene, capture and filter.
func (v *videoCtl) gameSetup(ctx context.Context) (VideoGameSetup, error) {
	var out VideoGameSetup
	inputs, err := v.cli.Inputs(ctx)
	if err != nil {
		return out, err
	}
	hasInput, hasSound := false, false
	for _, in := range inputs {
		hasInput = hasInput || in.Name == GameInputName
		hasSound = hasSound || in.Name == GameSoundName
	}
	out.Scene = hasInput && v.hasGameScene(ctx)
	out.Sound = hasSound || !v.canSound(ctx)
	out.SourceRecord = v.hasSourceRecord(ctx)
	if out.SourceRecord && hasInput {
		out.Filter, _ = v.cli.FilterExists(ctx, GameInputName, srFilter)
	}
	out.Ready = out.Scene && out.Sound && (out.Filter || !out.SourceRecord)
	return out, nil
}

// VideoGameSetup asks OBS how far game-only recording is set up.
func (l *Library) VideoGameSetup() (VideoGameSetup, error) {
	v := l.video()
	got := make(chan VideoGameSetup, 1) // the controller's result; not read when ask gave up (nothing shared)
	err := v.ask(videoMsg{fn: func() error {
		if err := v.connect(true); err != nil {
			return err
		}
		ctx, cancel := v.ctx()
		defer cancel()
		out, err := v.gameSetup(ctx)
		if err != nil {
			return err
		}
		got <- out
		return nil
	}})
	var out VideoGameSetup
	if err != nil {
		return out, err
	}
	select {
	case out = <-got:
	default:
	}
	return out, nil
}

func (v *videoCtl) hasSourceRecord(ctx context.Context) bool {
	if v.ver.Has("GetSourceFilterKindList") {
		kinds, err := v.cli.FilterKinds(ctx)
		if err == nil {
			for _, k := range kinds {
				if k == srKind {
					return true
				}
			}
			return false
		}
	}
	// older obs-websocket: ask the plugin itself; it answers with its own error for a made-up
	// source, while obs-websocket refuses the request when no such plugin is there
	_, err := v.cli.Vendor(ctx, "source-record", "record_stop", map[string]any{"source": "SetupMan check"})
	var re *obs.RequestError
	return !errors.As(err, &re)
}

// VideoSetupGame sets up game-only recording in OBS (D-301; the user confirmed it on the page, it changes
// the OBS scene collection): the scene "SetupMan game only" with SetupMan's own window capture "SetupMan
// game", scaled to fill OBS's picture, its capture of the game's sound "SetupMan game sound" (D-305), and with
// the Source Record plugin the filter "SetupMan video" on the picture's capture. Before each recording SetupMan points the capture at the running game's window, so it
// works for every game. Whatever is there already is kept; other sources in SetupMan's scene (an older
// version put the user's own game source there) are taken out of it, never deleted. SetupMan's filter on
// the user's own source from an older version is removed.
func (l *Library) VideoSetupGame() (VideoGameSetup, error) {
	v := l.video()
	got := make(chan VideoGameSetup, 1)
	err := v.ask(videoMsg{fn: func() error {
		if err := v.connect(true); err != nil {
			return err
		}
		ctx, cancel := v.ctx()
		defer cancel()
		if !v.hasGameScene(ctx) {
			if err := v.cli.CreateScene(ctx, GameSceneName); err != nil {
				return fmt.Errorf("making the scene: %w", err)
			}
			log.Printf("lap video: OBS scene %q made", GameSceneName)
		}
		inputs, err := v.cli.Inputs(ctx)
		if err != nil {
			return err
		}
		hasInput, hasSound := false, false
		for _, in := range inputs {
			hasInput = hasInput || in.Name == GameInputName
			hasSound = hasSound || in.Name == GameSoundName
		}
		items, err := v.cli.SceneItems(ctx, GameSceneName)
		if err != nil {
			return err
		}
		item, soundItem := 0, 0
		for _, it := range items {
			switch {
			case it.Source == GameInputName:
				item = it.ID
			case it.Source == GameSoundName:
				soundItem = it.ID
			default:
				if err := v.cli.RemoveSceneItem(ctx, GameSceneName, it.ID); err != nil {
					log.Printf("lap video: taking %q out of %q: %v", it.Source, GameSceneName, err)
				}
			}
		}
		switch {
		case !hasInput:
			// Windows Graphics Capture (method 2) of the game's window
			item, err = v.cli.CreateInput(ctx, GameSceneName, GameInputName, "window_capture", map[string]any{"method": 2, "priority": 2, "capture_audio": false, "cursor": false})
			if err != nil {
				return fmt.Errorf("adding SetupMan's game capture: %w", err)
			}
			log.Printf("lap video: OBS source %q made", GameInputName)
		case item == 0:
			if item, err = v.cli.AddToScene(ctx, GameSceneName, GameInputName); err != nil {
				return fmt.Errorf("adding SetupMan's game capture to the scene: %w", err)
			}
		}
		// the game's sound comes from its own capture (D-305): Source Record records that one, and the
		// picture's capture leaves its sound out, so the scene does not play the game twice
		if v.canSound(ctx) {
			switch {
			case !hasSound:
				if _, err := v.cli.CreateInput(ctx, GameSceneName, GameSoundName, appAudioKind, map[string]any{"priority": 2}); err != nil {
					return fmt.Errorf("adding SetupMan's game sound: %w", err)
				}
				log.Printf("lap video: OBS source %q made", GameSoundName)
			case soundItem == 0:
				if _, err := v.cli.AddToScene(ctx, GameSceneName, GameSoundName); err != nil {
					return fmt.Errorf("adding SetupMan's game sound to the scene: %w", err)
				}
			}
			if hasInput {
				if err := v.cli.SetInputSettings(ctx, GameInputName, map[string]any{"capture_audio": false}); err != nil {
					log.Printf("lap video: leaving the sound out of the game capture: %v", err)
				}
			}
		}
		if w, h, err := v.cli.Canvas(ctx); err == nil && w > 0 && h > 0 {
			if err := v.cli.FitToCanvas(ctx, GameSceneName, item, w, h); err != nil {
				log.Printf("lap video: fitting the game capture into the scene: %v", err)
			}
		}
		if v.hasSourceRecord(ctx) {
			if ok, err := v.cli.FilterExists(ctx, GameInputName, srFilter); err != nil {
				return err
			} else if !ok {
				dir := v.folder()
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return err
				}
				if err := v.cli.CreateFilter(ctx, GameInputName, srFilter, srKind, v.srSettings(ctx, dir, 0, 0)); err != nil {
					return fmt.Errorf("adding the Source Record filter: %w", err)
				}
				log.Printf("lap video: Source Record filter %q added to %q", srFilter, GameInputName)
			}
		}
		// an older version put SetupMan's filter on the user's own game source: take it off
		if old := v.cfg.GameSource; old != "" && old != GameInputName {
			if ok, _ := v.cli.FilterExists(ctx, old, srFilter); ok {
				if err := v.cli.RemoveFilter(ctx, old, srFilter); err == nil {
					log.Printf("lap video: SetupMan's old filter removed from OBS source %q", old)
				}
			}
		}
		v.srFailed, v.aimed = false, ""
		out, err := v.gameSetup(ctx)
		if err != nil {
			return err
		}
		got <- out
		return nil
	}})
	var out VideoGameSetup
	if err != nil {
		return out, err
	}
	select {
	case out = <-got:
	default:
	}
	return out, nil
}
