package library

import (
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/obs/obstest"
	"setupman/internal/settings"
	"setupman/internal/store"
)

func autoVideoLib(t *testing.T) (*Library, *fakeGame, *obstest.Server) {
	t.Helper()
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, st := newLib(t, g)
	fake, err := obstest.Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fake.Close)
	s := st.Load()
	s.Video = settings.VideoDefaults()
	s.Video.Enabled, s.Video.Address, s.Video.Folder = true, fake.Addr(), t.TempDir()
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	l.Apply()
	waitFor(t, "the connection to OBS", func() bool { return l.VideoStatus().Connected })
	return l, g, fake
}

func videoTel(laps int, inPit bool) game.Telemetry {
	return game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", CompletedLaps: laps,
		CurrentLapMs: 100, CurrentKnown: true, InPit: inPit, PitLaneKnown: true, InPitLane: inPit, Fuel: 30}
}

func feedVideo(l *Library, g *fakeGame, tl game.Telemetry) {
	l.feedTelemetry(g, tl, true)
	l.videoFeed(g, tl, true, time.Now())
}

// Auto mode: a stop by hand on track holds until the car has been back in the pits.
func TestVideoStopByHandHolds(t *testing.T) {
	l, g, fake := autoVideoLib(t)
	feedVideo(l, g, videoTel(0, false))
	waitFor(t, "the recording to start", func() bool { return l.VideoStatus().Recording })
	if err := l.VideoRecord(false); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		feedVideo(l, g, videoTel(0, false))
		time.Sleep(60 * time.Millisecond)
	}
	if fake.Recording() || l.VideoStatus().Recording {
		t.Fatal("auto mode started again right after the user stopped")
	}
	feedVideo(l, g, videoTel(0, true)) // back in the pits
	time.Sleep(60 * time.Millisecond)
	feedVideo(l, g, videoTel(0, false)) // out again: auto mode records again
	waitFor(t, "the next recording", func() bool { return fake.Recording() })
}

// A broken connection keeps SetupMan's recording its own: picked up again when OBS answers.
func TestVideoConnectionBlip(t *testing.T) {
	l, g, fake := autoVideoLib(t)
	feedVideo(l, g, videoTel(0, false))
	waitFor(t, "the recording to start", func() bool { return l.VideoStatus().Recording })
	id := l.VideoStatus().FileID
	fake.Drop()
	waitFor(t, "the broken connection", func() bool { return !l.VideoStatus().Connected })
	if err := l.VideoTest(); err != nil {
		t.Fatal(err)
	}
	vs := l.VideoStatus()
	if !vs.Recording || !vs.Owned || vs.FileID != id {
		t.Fatalf("after reconnecting: %+v (want recording %d, owned)", vs, id)
	}
	if err := l.VideoRecord(false); err != nil || fake.Recording() {
		t.Fatalf("stopping after the blip: %v, OBS records %v", err, fake.Recording())
	}
	if fs, _ := l.db.VideoFilesByStatus(store.VideoDone); len(fs) != 1 || fs[0].ID != id {
		t.Fatalf("files %+v", fs)
	}
}

// Laps of data packs never count for the keep rules.
func TestVideoKeepSkipsPackLaps(t *testing.T) {
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, _ := newLib(t, g)
	at := time.Now().Add(-time.Hour)
	for _, ext := range []string{"", "ABC"} {
		sess := &store.Session{Game: "acc", Car: "car", Track: "spa", Kind: "practice", StartedAt: at, Ext: ext}
		if err := l.db.InsertSession(sess); err != nil {
			t.Fatal(err)
		}
		f := &store.VideoFile{Game: "acc", SessionID: sess.ID, Path: "x.mp4", Owned: true, Zero: at, Status: store.VideoDone}
		if err := l.db.InsertVideoFile(f); err != nil {
			t.Fatal(err)
		}
		lp := &store.Lap{SessionID: sess.ID, At: at.Add(time.Minute), LapMs: 60_000, Valid: true}
		if err := l.db.InsertLap(lp); err != nil {
			t.Fatal(err)
		}
		if err := l.db.InsertVideoLap(store.VideoLap{LapID: lp.ID, FileID: f.ID, StartMs: 1000, LapMs: 60_000}); err != nil {
			t.Fatal(err)
		}
	}
	ks, err := l.db.VideoKeepLaps()
	if err != nil || len(ks) != 1 {
		t.Fatalf("keep laps %+v, %v (want only the user's own)", ks, err)
	}
}
