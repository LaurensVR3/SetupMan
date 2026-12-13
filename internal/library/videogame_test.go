package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/gamekit"
	"setupman/internal/obs/obstest"
	"setupman/internal/settings"
	"setupman/internal/store"
)

func gameOnlyLib(t *testing.T, plugin bool) (*Library, *settings.Store, *obstest.Server, string) {
	t.Helper()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fake.Close)
	fake.SourceRecord = plugin
	oldWindow := gameWindow // never a real game window that may be open on the PC
	gameWindow = func(...string) (gamekit.Window, bool) { return gamekit.Window{}, false }
	t.Cleanup(func() { gameWindow = oldWindow })
	dir := t.TempDir()
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Mode, s.Video.Address, s.Video.Folder = true, settings.VideoManual, fake.Addr(), dir
	s.Video.Picture = settings.PictureGame
	st.Save(s)
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })
	return l, st, fake, dir
}

// With Source Record: Set up (on request) adds SetupMan's scene, its own game capture and the filter on it
// (D-301); then the game is recorded by Source Record while OBS's own recording stays off (the user's
// stream and recordings are untouched).
func TestVideoGameOnlySourceRecord(t *testing.T) {
	l, _, fake, dir := gameOnlyLib(t, true)
	gs, err := l.VideoGameSetup()
	if err != nil || !gs.SourceRecord || gs.Scene || gs.Filter || gs.Ready {
		t.Fatalf("before setting up: %+v %v", gs, err)
	}
	// not set up yet: what OBS shows, and it says why
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if !fake.Recording() || l.VideoStatus().PictureNote == "" {
		t.Fatalf("fallback: recording %v, note %q", fake.Recording(), l.VideoStatus().PictureNote)
	}
	l.VideoRecord(false)

	if gs, err = l.VideoSetupGame(); err != nil || !gs.Ready || !gs.Filter || !gs.Scene {
		t.Fatalf("after setting up: %+v %v", gs, err)
	}
	if items := fake.ItemsOf(GameSceneName); len(items) != 2 || items[0] != GameInputName || items[1] != GameSoundName {
		t.Fatalf("SetupMan's scene holds %v", items)
	}
	// the picture's capture leaves the sound to SetupMan's sound capture, so the scene doesn't play the game twice (D-305)
	if set := fake.InputSet[GameInputName]; set["method"] != float64(2) || set["capture_audio"] != false {
		t.Fatalf("game capture settings %v", set)
	}
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if fake.Recording() || fake.SourceRecording() == "" || filepath.Dir(fake.SourceRecording()) != dir {
		t.Fatalf("OBS records %v, Source Record writes %q (want it in %s)", fake.Recording(), fake.SourceRecording(), dir)
	}
	if vs := l.VideoStatus(); !vs.Recording || !vs.Owned || vs.PictureNote != "" {
		t.Fatalf("status %+v", vs)
	}
	if set := fake.FilterSet[GameInputName+"/"+srFilter]; set["encoder"] != "nvenc" || set["keyint_sec"] != float64(1) {
		t.Fatalf("filter settings %v", set)
	}
	// Source Record records OBS's track 1, the mix that is streamed (Q-VID10, D-307)
	if set := fake.FilterSet[GameInputName+"/"+srFilter]; set["different_audio"] != true || set["audio_track"] != float64(1) || set["audio_source"] != "" {
		t.Fatalf("filter sound settings %v", set)
	}
	file := fake.SourceRecording()
	if err := l.VideoRecord(false); err != nil {
		t.Fatal(err)
	}
	if fake.SourceRecording() != "" {
		t.Fatal("Source Record still records")
	}
	files, _ := l.db.VideoFilesByStatus(store.VideoDone)
	if len(files) != 2 || files[1].Path != file {
		t.Fatalf("files %+v, want the last at %s", files, file)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	// setting up again changes nothing
	if gs, err = l.VideoSetupGame(); err != nil || !gs.Ready || len(fake.ItemsOf(GameSceneName)) != 2 {
		t.Fatalf("again: %+v %v, scene %v", gs, err, fake.ItemsOf(GameSceneName))
	}
}

// Without the plugin: Set up makes SetupMan's scene with its game capture; it is shown while recording and
// the usual one afterwards; never while streaming, and when streaming starts the usual scene comes back.
func TestVideoGameOnlyScene(t *testing.T) {
	l, _, fake, _ := gameOnlyLib(t, false)
	gs, err := l.VideoSetupGame()
	if err != nil || !gs.Ready || gs.Filter || gs.SourceRecord {
		t.Fatalf("set up without the plugin: %+v %v", gs, err)
	}
	l.VideoRecord(true)
	if !fake.Recording() || fake.CurrentScene() != GameSceneName {
		t.Fatalf("recording %v in scene %q", fake.Recording(), fake.CurrentScene())
	}
	l.VideoRecord(false)
	if fake.CurrentScene() != "Stream" {
		t.Fatalf("scene after recording %q", fake.CurrentScene())
	}
	// streaming: no switch
	fake.SetStreaming(true)
	l.VideoRecord(true)
	if fake.CurrentScene() != "Stream" || l.VideoStatus().PictureNote == "" {
		t.Fatalf("while streaming: scene %q, note %q", fake.CurrentScene(), l.VideoStatus().PictureNote)
	}
	l.VideoRecord(false)
	fake.SetStreaming(false)
	// streaming starts during a game-only recording
	l.VideoRecord(true)
	waitFor(t, "the game-only scene", func() bool { return fake.CurrentScene() == GameSceneName })
	fake.SetStreaming(true)
	waitFor(t, "the usual scene back for the stream", func() bool { return fake.CurrentScene() == "Stream" })
	if !fake.Recording() {
		t.Error("the recording stopped")
	}
	l.VideoRecord(false)
}

// An older version's setup (D-299/D-300): SetupMan's scene held the user's own source, and SetupMan's
// filter was on it. Set up takes the source out of SetupMan's scene (it stays in OBS) and removes the old
// filter; the user's own scenes are untouched.
func TestVideoSetupGameOlderSetup(t *testing.T) {
	l, st, fake, _ := gameOnlyLib(t, true)
	fake.SceneList = []string{"Stream", "Game only", GameSceneName}
	fake.SceneItems = map[string][]string{GameSceneName: {"Game Capture"}}
	fake.Filters = map[string]string{"Game Capture/" + srFilter: srKind}
	fake.FilterSet = map[string]map[string]any{"Game Capture/" + srFilter: {}}
	s := st.Load()
	s.Video.GameSource, s.Video.GameScene = "Game Capture", GameSceneName
	st.Save(s)
	l.Apply()
	if _, err := l.VideoSetupGame(); err != nil {
		t.Fatal(err)
	}
	if items := fake.ItemsOf(GameSceneName); len(items) != 3 || items[0] != "" || items[1] != GameInputName || items[2] != GameSoundName {
		t.Fatalf("SetupMan's scene holds %v", items)
	}
	if _, old := fake.Filters["Game Capture/"+srFilter]; old {
		t.Error("the old filter is still on the user's source")
	}
	if _, ok := fake.Filters[GameInputName+"/"+srFilter]; !ok {
		t.Error("no filter on SetupMan's game capture")
	}
}

func TestOBSWindow(t *testing.T) {
	w := gamekit.Window{Title: "AC2  ", Class: "UnrealWindow", Exe: "AC2-Win64-Shipping.exe"}
	if got := obsWindow(w); got != "AC2  :UnrealWindow:AC2-Win64-Shipping.exe" {
		t.Errorf("got %q", got)
	}
	w = gamekit.Window{Title: "Race #1: Spa", Class: "x", Exe: "a.exe"}
	if got := obsWindow(w); got != "Race #221#3A Spa:x:a.exe" {
		t.Errorf("got %q", got)
	}
}

// Source Record's encoder (D-302): the make of OBS's own; HEVC for a picture wider than H.264 takes;
// scaled down only when no HEVC encoder is known.
func TestSREncoder(t *testing.T) {
	for _, c := range []struct {
		obs   string
		w, h  int
		enc   string
		scale bool
	}{
		{"obs_nvenc_h264_tex", 5120, 1440, "nvenc_hevc", false}, // the rig
		{"obs_nvenc_h264_tex", 2560, 1080, "nvenc", false},
		{"nvenc", 1920, 1080, "nvenc", false},
		{"h264_texture_amf", 7680, 1440, "amd_hevc", false},
		{"amd", 2560, 1440, "amd", false},
		{"obs_qsv11_v2", 5120, 1440, "obs_qsv11_hevc", false},
		{"obs_x264", 5120, 1440, "x264", true},
		{"", 1920, 1080, "x264", false},
	} {
		enc, scale := srEncoder(c.obs, c.w, c.h)
		if enc != c.enc || scale != c.scale {
			t.Errorf("srEncoder(%q, %d, %d) = %q, %v; want %q, %v", c.obs, c.w, c.h, enc, scale, c.enc, c.scale)
		}
	}
}

// OBS's colour format and a recording's data rate (D-299): only formats many devices can't play
// and very high rates are mentioned.
func TestVideoFormatNotes(t *testing.T) {
	for f, warn := range map[string]bool{"": false, "NV12": false, "i420": false, "I444": true, "P010": true, "BGRA": true} {
		if got := colorNote(f) != ""; got != warn {
			t.Errorf("colour format %q: warning %v, want %v", f, got, warn)
		}
	}
	if rateNote(14_504_628_643, 490) == "" { // the rig's first recording: about 237 Mbit/s
		t.Error("no note for 237 Mbit/s")
	}
	if n := rateNote(3_000_000_000, 490); n != "" { // about 49 Mbit/s
		t.Errorf("note for 49 Mbit/s: %s", n)
	}
	l, _, fake, _ := gameOnlyLib(t, false)
	if vs := l.VideoStatus(); vs.ColorNote != "" {
		t.Fatalf("NV12 gives a note: %s", vs.ColorNote)
	}
	fake.Color = "I444"
	if err := l.VideoTest(); err != nil {
		t.Fatal(err)
	}
	if vs := l.VideoStatus(); vs.ColorNote == "" {
		t.Fatal("no note for I444")
	}
}

func TestFitInside(t *testing.T) {
	for _, c := range []struct {
		w, h, bw, bh, ww, wh int
		ok                   bool
	}{
		{5120, 1440, 2560, 1080, 2560, 720, true}, // super-wide game, OBS output 2560 × 1080
		{7680, 1440, 4096, 4096, 4096, 768, true}, // triple screen, no output size known
		{3440, 1440, 1920, 1080, 1920, 804, true}, // keeps the shape, even numbers
		{2560, 1080, 2560, 1080, 0, 0, false},     // fits already
		{1920, 1080, 2560, 1080, 0, 0, false},     // never scaled up
		{0, 0, 2560, 1080, 0, 0, false},           // size unknown
	} {
		w, h, ok := fitInside(c.w, c.h, c.bw, c.bh)
		if w != c.ww || h != c.wh || ok != c.ok {
			t.Errorf("fitInside(%d, %d, %d, %d) = %d, %d, %v; want %d, %d, %v", c.w, c.h, c.bw, c.bh, w, h, ok, c.ww, c.wh, c.ok)
		}
	}
}

// startGameOnly sets up game-only recording with Source Record (D-300 tests).
func startGameOnly(t *testing.T, l *Library) {
	t.Helper()
	if _, err := l.VideoSetupGame(); err != nil {
		t.Fatal(err)
	}
}

// A game picture wider than H.264 takes (5120 × 1440 on the rig): NVENC H.264 refused it even scaled down
// (rig 2026-12-08), so Source Record records it at full size with HEVC (D-302); a game that fits is
// recorded with H.264. Without a known HEVC encoder the picture is scaled down to OBS's output size.
func TestVideoGameOnlySuperWide(t *testing.T) {
	l, _, fake, dir := gameOnlyLib(t, true)
	fake.SourceW, fake.SourceH = 5120, 1440
	startGameOnly(t, l)
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	file := fake.SourceRecording()
	if file == "" || filepath.Dir(file) != dir || fake.Recording() {
		t.Fatalf("Source Record writes %q, OBS records %v", file, fake.Recording())
	}
	key := GameInputName + "/" + srFilter
	if set := fake.FilterSet[key]; set["encoder"] != "nvenc_hevc" || set["scale"] != nil {
		t.Fatalf("filter settings %v, want HEVC at full size", set)
	}
	if vs := l.VideoStatus(); !vs.Recording || vs.PictureNote != "" {
		t.Fatalf("status %+v", vs)
	}
	l.VideoRecord(false)
	files, _ := l.db.VideoFilesByStatus(store.VideoDone)
	if len(files) != 1 || files[0].Path != file {
		t.Fatalf("files %+v, want one at %s", files, file)
	}

	// a game that fits is recorded with H.264 at its own size
	fake.SourceW, fake.SourceH = 1920, 1080
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if set := fake.FilterSet[key]; set["encoder"] != "nvenc" || set["scale"] != nil {
		t.Fatalf("filter settings %v, want H.264 without scaling", set)
	}
	l.VideoRecord(false)

	// OBS records with x264: scaled down to OBS's output size
	fake.SourceW, fake.SourceH, fake.RecEncoder = 5120, 1440, "x264"
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if set := fake.FilterSet[key]; set["encoder"] != "x264" || set["scale"] != true || set["resolution"] != "2560x720" {
		t.Fatalf("filter settings %v, want x264 scaled to 2560x720", set)
	}
	if fake.SourceRecording() == "" {
		t.Fatal("Source Record writes nothing")
	}
	l.VideoRecord(false)
}

// Source Record says "started" but writes nothing (an encoder problem, D-300): SetupMan sees that no
// file came, stops it and records with OBS instead, saying why; it tries Source Record again after
// Settings are saved.
func TestVideoGameOnlyNoFile(t *testing.T) {
	old := srWait
	srWait = 300 * time.Millisecond
	defer func() { srWait = old }()
	l, _, fake, _ := gameOnlyLib(t, true)
	fake.SourceFail = true
	startGameOnly(t, l)
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if !fake.Recording() || fake.SourceRecording() != "" {
		t.Fatalf("OBS records %v, Source Record writes %q", fake.Recording(), fake.SourceRecording())
	}
	if vs := l.VideoStatus(); !vs.Recording || vs.PictureNote != srFailNote {
		t.Fatalf("status %+v", vs)
	}
	l.VideoRecord(false)
	all, _ := l.db.VideoFilesByStatus(store.VideoDone)
	if len(all) != 1 || all[0].Mode != recScene { // OBS records SetupMan's game-only scene
		t.Fatalf("files %+v, want only OBS's recording of the game-only scene", all)
	}

	// the next recording goes straight to OBS (no wait for Source Record again)
	n := len(fake.Requests())
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	for _, r := range fake.Requests()[n:] {
		if r == "CallVendorRequest" {
			t.Fatal("Source Record was tried again before Settings were saved")
		}
	}
	l.VideoRecord(false)

	// Settings saved, the problem fixed: Source Record again
	fake.SourceFail = false
	l.Apply()
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if fake.SourceRecording() == "" || l.VideoStatus().PictureNote != "" {
		t.Fatalf("Source Record writes %q, note %q", fake.SourceRecording(), l.VideoStatus().PictureNote)
	}
	l.VideoRecord(false)
}

// OBS reports a running time that lags until its first frames are written (rig 2026-12-08, D-302): such
// readings don't place the video in time. Later, when OBS drops frames, readings that stay off for a
// while move the time for the laps that follow.
func TestVideoAnchorAfterFirstFrames(t *testing.T) {
	oldFrom := videoAnchorFrom
	videoAnchorFrom = 400
	defer func() { videoAnchorFrom = oldFrom }()
	l, _, fake, _ := gameOnlyLib(t, false)
	fake.SetLag(300 * time.Millisecond)
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	v := l.video()
	read := func(n int) time.Time {
		for range n {
			time.Sleep(60 * time.Millisecond)
			v.ask(videoMsg{fn: func() error { v.anchor(); return nil }})
		}
		files, _ := l.db.VideoFilesByStatus(store.VideoRecording)
		if len(files) != 1 {
			t.Fatalf("recordings %+v", files)
		}
		return files[0].Zero
	}
	// a reading in the first moments would put the first frame 300 ms early
	want := fake.StartedAt().Add(300 * time.Millisecond)
	if d := read(12 + videoAnchorN).Sub(want); d < -60*time.Millisecond || d > 60*time.Millisecond {
		t.Fatalf("first frame %v off", d)
	}
	// OBS drops 600 ms of frames: after a few readings the next laps are placed with the new time
	time.Sleep(time.Second) // the running time stays above videoAnchorFrom with the larger lag
	fake.SetLag(900 * time.Millisecond)
	want = want.Add(600 * time.Millisecond)
	if d := read(videoDriftN + 1).Sub(want); d < -60*time.Millisecond || d > 60*time.Millisecond {
		t.Fatalf("after the dropped frames: %v off", d)
	}
	l.VideoRecord(false)
}

// A setup from 1.0.21 has no sound capture (silent recordings, rig 2026-12-08): Settings asks to set up again, which
// adds it; SetupMan points it at the game with the picture. OBS without Application Audio Capture needs none (D-305).
func TestVideoGameSound(t *testing.T) {
	l, _, fake, _ := gameOnlyLib(t, true)
	fake.NoAppAudio = true
	gs, err := l.VideoSetupGame()
	if err != nil || !gs.Ready || !gs.Sound || len(fake.ItemsOf(GameSceneName)) != 1 {
		t.Fatalf("without Application Audio Capture: %+v %v, scene %v", gs, err, fake.ItemsOf(GameSceneName))
	}
	fake.NoAppAudio = false
	if gs, err = l.VideoGameSetup(); err != nil || gs.Ready || gs.Sound {
		t.Fatalf("a setup without sound: %+v %v", gs, err)
	}
	if gs, err = l.VideoSetupGame(); err != nil || !gs.Ready || !gs.Sound {
		t.Fatalf("set up again: %+v %v", gs, err)
	}
	if set := fake.InputSet[GameSoundName]; set["priority"] != float64(2) {
		t.Fatalf("sound capture settings %v", set)
	}
	old := gameWindow
	gameWindow = func(exes ...string) (gamekit.Window, bool) {
		return gamekit.Window{Title: "AC2  ", Class: "UnrealWindow", Exe: "AC2-Win64-Shipping.exe", W: 1920, H: 1080}, true
	}
	defer func() { gameWindow = old }()
	v := l.video()
	done := make(chan struct{})
	v.ask(videoMsg{fn: func() error { v.aim("acc"); close(done); return nil }})
	<-done
	want := "AC2  :UnrealWindow:AC2-Win64-Shipping.exe"
	if fake.InputSet[GameInputName]["window"] != want || fake.InputSet[GameSoundName]["window"] != want {
		t.Fatalf("picture %v, sound %v, want both at the game", fake.InputSet[GameInputName], fake.InputSet[GameSoundName])
	}
}

// Issue #13: a recording started by hand in the game's menus, before a session (a rally before the stage
// loads), still shows the running game, not the window of the game recorded before.
func TestVideoManualStartBeforeSession(t *testing.T) {
	l, _, fake, _ := gameOnlyLib(t, false)
	if _, err := l.VideoSetupGame(); err != nil {
		t.Fatal(err)
	}
	old := gameWindow
	gameWindow = func(exes ...string) (gamekit.Window, bool) {
		return gamekit.Window{Title: "acr", Class: "UnrealWindow", Exe: "AC2-Win64-Shipping.exe", W: 1920, H: 1080}, true
	}
	defer func() { gameWindow = old }()
	v := l.video()
	v.aimed = "other:x:acs.exe" // aimed at another game earlier
	fake.InputSet[GameInputName] = map[string]any{"window": v.aimed}
	g := l.games[0]
	l.videoFeed(g, game.Telemetry{}, true, time.Now()) // running, in the menus: no session yet
	waitFor(t, "the running game", func() bool {
		done := make(chan bool, 1)
		v.ask(videoMsg{fn: func() error { done <- !v.running[g.ID()].IsZero(); return nil }})
		return <-done
	})
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	defer l.VideoRecord(false)
	if w := fake.InputSet[GameInputName]["window"]; w != "acr:UnrealWindow:AC2-Win64-Shipping.exe" {
		t.Fatalf("the capture shows %v", w)
	}
}
