package library

import (
	"os"
	"path/filepath"
	"testing"

	"setupman/internal/game"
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

// With Source Record: the filter is added only on request, then the game is recorded by it while
// OBS's own recording stays off (the user's stream and recordings are untouched).
func TestVideoGameOnlySourceRecord(t *testing.T) {
	l, st, fake, dir := gameOnlyLib(t, true)
	lists, err := l.VideoOBSLists()
	if err != nil || !lists.SourceRecord || len(lists.Sources) != 2 || len(lists.Scenes) != 2 || lists.Filter {
		t.Fatalf("lists %+v %v", lists, err)
	}
	// not set up yet: what OBS shows, and it says why
	if err := l.VideoRecord(true); err != nil {
		t.Fatal(err)
	}
	if !fake.Recording() || l.VideoStatus().PictureNote == "" {
		t.Fatalf("fallback: recording %v, note %q", fake.Recording(), l.VideoStatus().PictureNote)
	}
	l.VideoRecord(false)

	if err := l.VideoSetupGame("Game Capture"); err != nil {
		t.Fatal(err)
	}
	s := st.Load()
	s.Video.GameSource = "Game Capture"
	st.Save(s)
	l.Apply()
	if lists, _ = l.VideoOBSLists(); !lists.Filter {
		t.Fatal("the filter is not seen after setting it up")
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
}

// Without the plugin: the game-only scene is shown while recording and the usual one afterwards;
// never while streaming, and when streaming starts the usual scene comes back at once.
func TestVideoGameOnlyScene(t *testing.T) {
	l, st, fake, _ := gameOnlyLib(t, false)
	if err := l.VideoSetupGame("Game Capture"); err == nil {
		t.Error("filter set up without the plugin")
	}
	s := st.Load()
	s.Video.GameScene = "Game only"
	st.Save(s)
	l.Apply()
	l.VideoRecord(true)
	if !fake.Recording() || fake.CurrentScene() != "Game only" {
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
	waitFor(t, "the game-only scene", func() bool { return fake.CurrentScene() == "Game only" })
	fake.SetStreaming(true)
	waitFor(t, "the usual scene back for the stream", func() bool { return fake.CurrentScene() == "Stream" })
	if !fake.Recording() {
		t.Error("the recording stopped")
	}
	l.VideoRecord(false)
}
