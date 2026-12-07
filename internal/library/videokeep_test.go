package library

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/mp4cut"
	"setupman/internal/settings"
	"setupman/internal/store"
)

func TestVideoKeepSet(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	lap := func(id, sess int64, ms int, valid bool, kind, track string, star bool) store.VideoKeepLap {
		return store.VideoKeepLap{VideoLap: store.VideoLap{LapID: id, FileID: sess, LapMs: ms, Starred: star}, Valid: valid,
			At: at.Add(time.Duration(id) * time.Minute), SessionID: sess, Kind: kind, Game: "acc", Car: "car", Track: track}
	}
	laps := []store.VideoKeepLap{
		lap(1, 1, 100_000, true, "practice", "spa", false),
		lap(2, 1, 99_000, true, "practice", "spa", false),  // session 1 best, best at Spa
		lap(3, 1, 98_000, false, "practice", "spa", false), // faster but invalid
		lap(4, 2, 99_500, true, "practice", "spa", true),   // starred; session 2 best
		lap(5, 2, 101_000, true, "practice", "spa", false),
		lap(6, 3, 120_000, true, "race", "monza", false),
		lap(7, 3, 119_000, true, "race", "monza", false),
	}
	cfg := settings.VideoDefaults()
	cfg.KeepLast = 2
	got := videoKeepSet(laps, cfg)
	want := map[int64]string{2: keepPB, 4: keepStarred, 6: keepRace, 7: keepPB}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("lap %d: %q, want %q", id, got[id], w)
		}
	}
	for _, id := range []int64{1, 3, 5} {
		if got[id] != "" {
			t.Errorf("lap %d kept: %q", id, got[id])
		}
	}
	// everything off except stars
	cfg.KeepPB, cfg.KeepSessionBest, cfg.KeepRaces, cfg.KeepLast = false, false, false, 0
	got = videoKeepSet(laps, cfg)
	if len(got) != 1 || got[4] != keepStarred {
		t.Errorf("only stars: %v", got)
	}
	cfg.KeepLast = 3
	if got = videoKeepSet(laps, cfg); len(got) != 4 || got[5] != keepLast {
		t.Errorf("last 3: %v", got)
	}
}

// Over the disk limit the oldest recording goes, its kept laps cut out into one clip first.
func TestVideoTidy(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	folder := setupFolder(t)
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, _ := newLib(t, g)
	dir := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(dir, name)
		out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30:duration=30",
			"-c:v", "libx264", "-preset", "veryfast", "-g", "30", "-pix_fmt", "yuv420p", p).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v %s", err, out)
		}
		return p
	}
	old, newer, users := mk("old.mp4"), mk("new.mp4"), mk("users.mp4")
	start := time.Now().Add(-2 * time.Hour)
	sess := &store.Session{Game: "acc", Car: "car", Track: "spa", Kind: "practice", StartedAt: start}
	if err := l.db.InsertSession(sess); err != nil {
		t.Fatal(err)
	}
	file := func(p string, owned bool, zero time.Time) *store.VideoFile {
		fi, _ := os.Stat(p)
		f := &store.VideoFile{Game: "acc", SessionID: sess.ID, Path: p, Owned: owned, Zero: zero, Status: store.VideoDone, Bytes: fi.Size(), Format: "hybrid_mp4"}
		if err := l.db.InsertVideoFile(f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	fOld, fNew, fUser := file(old, true, start), file(newer, true, start.Add(time.Hour)), file(users, false, start.Add(-time.Hour))
	addLap := func(f *store.VideoFile, startMs int64, ms int, valid bool) int64 {
		lp := &store.Lap{SessionID: sess.ID, At: f.Zero.Add(time.Duration(startMs+int64(ms)) * time.Millisecond), LapMs: ms, Valid: valid}
		if err := l.db.InsertLap(lp); err != nil {
			t.Fatal(err)
		}
		if err := l.db.InsertVideoLap(store.VideoLap{LapID: lp.ID, FileID: f.ID, StartMs: startMs, LapMs: ms}); err != nil {
			t.Fatal(err)
		}
		return lp.ID
	}
	best := addLap(fOld, 5_000, 6_000, true) // the best lap: kept
	addLap(fOld, 11_000, 7_000, true)        // slower: goes with the recording
	addLap(fNew, 4_000, 6_500, true)
	addLap(fUser, 2_000, 8_000, true) // the user's own recording (slower): never touched

	cfg := settings.VideoDefaults()
	cfg.Enabled, cfg.KeepLast, cfg.KeepRaces = true, 0, false
	cfg.KeepSessionBest = false // only the best on video
	r := l.videoTidy(cfg, nil)
	if r.removed != 0 || r.used != fOld.Bytes+fNew.Bytes {
		t.Fatalf("under the limit: %+v", r)
	}
	// a limit below the two own recordings: the old one goes, its best lap cut out
	r = l.tidyTo(cfg, fNew.Bytes+fOld.Bytes/2, nil)
	if r.removed != 1 || r.clips != 1 {
		t.Fatalf("tidy: %+v", r)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the old recording is still there")
	}
	for _, p := range []string{newer, users} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
		}
	}
	vids, err := l.db.VideosOfLaps([]int64{best})
	v, ok := vids[best]
	if err != nil || !ok || v.File.Kind != "clip" || v.File.SourceID != fOld.ID {
		t.Fatalf("best lap's video: %+v %v", v, err)
	}
	// the clip starts at the keyframe at or before 2 s (5 s − 3 s): keyframes every second
	if d := v.File.Zero.Sub(start) - 2*time.Second; v.StartMs != 3000 || d < -time.Millisecond || d > time.Millisecond { // times are kept to the ms
		t.Errorf("lap at %d ms in the clip, clip from %v", v.StartMs, v.File.Zero.Sub(start))
	}
	in, err := mp4cut.Probe(v.File.Path)
	if err != nil || in.Duration < 10*time.Second || in.Duration > 11500*time.Millisecond {
		t.Errorf("clip %+v %v", in, err)
	}
	// unchanged rules: nothing more to do
	if r = l.tidyTo(cfg, fNew.Bytes+fOld.Bytes/2, nil); r.removed != 0 || r.clips != 0 {
		t.Errorf("second run: %+v", r)
	}
}
