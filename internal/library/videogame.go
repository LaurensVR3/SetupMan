package library

// Game-only picture for lap video (spec D-288 Q-VID5, D-292). Two ways, chosen in Settings:
//   - the Source Record plugin records one OBS source (the game capture) by itself, beside whatever
//     OBS records or streams. SetupMan adds one filter, "SetupMan video", to that source, only
//     when the user presses Set up (it changes the OBS scene collection), and starts and stops it.
//   - without the plugin, OBS's own recording of a game-only scene the user made: SetupMan shows
//     that scene while it records and the usual scene again afterwards, but only when OBS is not
//     streaming (viewers would see the switch); if streaming starts, the usual scene comes back.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"time"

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
	if v.cfg.GameSource != "" {
		if ok, _ := v.cli.FilterExists(ctx, v.cfg.GameSource, srFilter); ok {
			if !v.srFailed {
				return picture{mode: recSource}
			}
			failNote = srFailNote
		}
	}
	if v.cfg.GameScene != "" {
		if streaming, _ := v.cli.StreamActive(ctx); !streaming {
			return picture{recScene, failNote}
		}
		return picture{recMain, "OBS is streaming, so SetupMan does not switch to the game-only scene: this recording shows what the stream shows."}
	}
	if failNote != "" {
		return picture{recMain, failNote}
	}
	return picture{recMain, "Game only is not set up yet: this recording shows what OBS shows."}
}

// srFailNote explains why a recording does not use Source Record after it wrote no file (D-300).
const srFailNote = "OBS's Source Record plugin did not write a video file of the game, so this recording shows what OBS shows. " +
	"OBS's log (Help → Log Files) names the cause, often an encoder that can't take the game's picture size. " +
	"SetupMan tries Source Record again when OBS is restarted or Settings are saved."

// srWait: how long Source Record has to create its file after it said it started (a variable for tests).
var srWait = 5 * time.Second

// srMaxSide: the widest picture every encoder takes (NVENC and AMD H.264 stop at 4096 px).
const srMaxSide = 4096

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

// srScale is the Source Record scale setting for the game source: the game's picture scaled down to fit
// OBS's output size (and 4096 px), so a super-wide game (e.g. 5120 × 1440) is still recorded (D-300).
func (v *videoCtl) srScale(ctx context.Context, src string) map[string]any {
	off := map[string]any{"scale": false}
	w, h, err := v.cli.SourceSize(ctx, src)
	if err != nil || w == 0 {
		return off
	}
	bw, bh, err := v.cli.Output(ctx)
	if err != nil || bw <= 0 || bh <= 0 {
		bw, bh = srMaxSide, srMaxSide
	}
	sw, sh, ok := fitInside(w, h, min(bw, srMaxSide), min(bh, srMaxSide))
	if !ok {
		return off
	}
	log.Printf("lap video: the game's picture (%d × %d) is recorded at %d × %d", w, h, sw, sh)
	return map[string]any{"scale": true, "resolution": fmt.Sprintf("%dx%d", sw, sh), "width": sw, "height": sh}
}

// errSRNoFile: Source Record started without writing a file; the recording is made by OBS instead.
var errSRNoFile = errors.New("Source Record wrote no file")

// startSource starts the Source Record filter on the game source.
func (v *videoCtl) startSource(ctx context.Context, gameID string, session int64, dir string) error {
	src := v.cfg.GameSource
	format := "fragmented_mp4"
	if v.ver.AtLeast(30, 2) {
		format = "hybrid_mp4"
	}
	// the folder and format follow SetupMan's settings (the user may have changed the folder)
	set := map[string]any{"path": dir, "rec_format": format, "filename_formatting": srName}
	for k, x := range v.srScale(ctx, src) {
		set[k] = x
	}
	if err := v.cli.SetFilterSettings(ctx, src, srFilter, set); err != nil {
		v.setStatus(func(s *VideoStatus) { s.Error = "Source Record: " + err.Error() })
		return err
	}
	t0 := time.Now()
	_, err := v.cli.Vendor(ctx, "source-record", "record_start", map[string]any{"source": src, "filter": srFilter})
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
		if _, err := v.cli.Vendor(ctx, "source-record", "record_stop", map[string]any{"source": src, "filter": srFilter}); err != nil {
			log.Printf("lap video: stopping Source Record: %v", err)
		}
		v.srFailed = true
		log.Printf("lap video: Source Record on %q said it started but wrote no file in %s within %s (OBS's log names the cause); using OBS's recording", src, dir, srWait)
		return errSRNoFile
	}
	f := store.VideoFile{Game: gameID, SessionID: session, Owned: true, Zero: zero, Status: store.VideoRecording, Format: format, OBS: v.ver.OBS, Mode: recSource, Path: path}
	if err := v.l.db.InsertVideoFile(&f); err != nil {
		log.Printf("lap video: %v", err)
	}
	v.cur = &videoRec{file: f, owned: true, mode: recSource, game: gameID, started: zero, anchors: videoAnchorN, pathAt: t1.Add(3 * time.Second), confirmed: true}
	log.Printf("lap video: recording the game only (Source Record on %q, folder %s)", src, dir)
	v.showRec()
	return nil
}

// stopSource stops the Source Record filter; the file is the newest in the video folder.
func (v *videoCtl) stopSource(ctx context.Context, why string) {
	if _, err := v.cli.Vendor(ctx, "source-record", "record_stop", map[string]any{"source": v.cfg.GameSource, "filter": srFilter}); err != nil {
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
	if cur, _, err := v.cli.Scenes(ctx); err == nil && cur == v.cfg.GameScene {
		if err := v.cli.SetScene(ctx, c.scene); err != nil {
			log.Printf("lap video: showing scene %q again: %v", c.scene, err)
		}
	}
	c.scene = ""
}

// VideoOBSLists are OBS's scenes and sources, for the game-only choices in Settings.
type VideoOBSLists struct {
	Scenes       []string `json:"scenes"`
	Sources      []string `json:"sources"`
	SourceRecord bool     `json:"sourceRecord"` // the Source Record plugin is installed
	Filter       bool     `json:"filter"`       // the chosen source has SetupMan's filter
}

// VideoOBSLists asks OBS for its scenes and sources.
func (l *Library) VideoOBSLists() (VideoOBSLists, error) {
	v := l.video()
	got := make(chan VideoOBSLists, 1) // the controller's result; not read when ask gave up (nothing shared)
	err := v.ask(videoMsg{fn: func() error {
		var out VideoOBSLists
		if err := v.connect(true); err != nil {
			return err
		}
		ctx, cancel := v.ctx()
		defer cancel()
		_, scenes, err := v.cli.Scenes(ctx)
		if err != nil {
			return err
		}
		inputs, err := v.cli.Inputs(ctx)
		if err != nil {
			return err
		}
		out.Scenes = scenes
		for _, in := range inputs {
			out.Sources = append(out.Sources, in.Name)
		}
		sort.Strings(out.Sources)
		out.SourceRecord = v.hasSourceRecord(ctx)
		if out.SourceRecord && v.cfg.GameSource != "" {
			out.Filter, _ = v.cli.FilterExists(ctx, v.cfg.GameSource, srFilter)
		}
		got <- out
		return nil
	}})
	var out VideoOBSLists
	if err != nil {
		return out, err
	}
	select {
	case out = <-got:
	default:
	}
	if out.Scenes == nil {
		out.Scenes = []string{}
	}
	if out.Sources == nil {
		out.Sources = []string{}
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

// GameSceneName is the game-only scene SetupMan makes in OBS on request (D-299).
const GameSceneName = "SetupMan game only"

// VideoMakeGameScene makes the game-only scene in OBS for the user (D-299; they confirmed it on the
// page, it changes the OBS scene collection): a new scene with only the chosen source in it,
// scaled to fill OBS's picture. The source is the same one as in the user's own scenes, not a copy.
// An existing scene of that name is used as it is. Returns the scene's name.
func (l *Library) VideoMakeGameScene(source string) (string, error) {
	v := l.video()
	err := v.ask(videoMsg{fn: func() error {
		if err := v.connect(true); err != nil {
			return err
		}
		ctx, cancel := v.ctx()
		defer cancel()
		inputs, err := v.cli.Inputs(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, in := range inputs {
			found = found || in.Name == source
		}
		if !found {
			return fmt.Errorf("OBS has no source named %q", source)
		}
		_, scenes, err := v.cli.Scenes(ctx)
		if err != nil {
			return err
		}
		for _, s := range scenes {
			if s == GameSceneName {
				return nil // made before (or by the user): leave it as it is
			}
		}
		if err := v.cli.CreateScene(ctx, GameSceneName); err != nil {
			return fmt.Errorf("making the scene: %w", err)
		}
		item, err := v.cli.AddToScene(ctx, GameSceneName, source)
		if err != nil {
			return fmt.Errorf("adding %q to the scene: %w", source, err)
		}
		if w, h, err := v.cli.Canvas(ctx); err == nil && w > 0 && h > 0 {
			if err := v.cli.FitToCanvas(ctx, GameSceneName, item, w, h); err != nil {
				log.Printf("lap video: fitting %q into the game-only scene: %v", source, err)
			}
		}
		log.Printf("lap video: OBS scene %q made with source %q", GameSceneName, source)
		return nil
	}})
	if err != nil {
		return "", err
	}
	return GameSceneName, nil
}

// VideoSetupGame adds SetupMan's Source Record filter to an OBS source (the user confirmed it on the
// page); without the plugin it says so.
func (l *Library) VideoSetupGame(source string) error {
	v := l.video()
	return v.ask(videoMsg{fn: func() error {
		if err := v.connect(true); err != nil {
			return err
		}
		ctx, cancel := v.ctx()
		defer cancel()
		if !v.hasSourceRecord(ctx) {
			return errors.New("the Source Record plugin is not installed in OBS")
		}
		if ok, err := v.cli.FilterExists(ctx, source, srFilter); err != nil {
			return err
		} else if ok {
			return nil
		}
		dir := v.folder()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		set := map[string]any{"path": dir, "filename_formatting": srName, "rec_format": "hybrid_mp4", "record_mode": 0,
			"split_file": false, "record_max_seconds": 0, "remove_after_record": false}
		if !v.ver.AtLeast(30, 2) {
			set["rec_format"] = "fragmented_mp4"
		}
		if err := v.cli.CreateFilter(ctx, source, srFilter, srKind, set); err != nil {
			return fmt.Errorf("adding the filter to %q: %w", source, err)
		}
		log.Printf("lap video: Source Record filter %q added to OBS source %q", srFilter, source)
		return nil
	}})
}
