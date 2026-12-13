package backupfolder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRestoreTelemetry(t *testing.T) {
	s, _, _ := newStore(t)
	src := t.TempDir()
	old(t, filepath.Join(src, "a.ld"), "lap a")
	old(t, filepath.Join(src, "car", "b.ld"), "lap b")
	busy, active := false, false
	s.Busy = func() bool { return busy }
	s.Telemetry = func() []GameDir { return []GameDir{{Game: "ace", Dir: src, Active: active}} }
	s.SetTelemetry("ace", true)
	s.CopyTelemetry()
	if p, err := s.PlanRestore("ace"); err != nil || p.Files != 0 {
		t.Fatal(p, err)
	}
	os.Remove(filepath.Join(src, "a.ld"))
	os.RemoveAll(filepath.Join(src, "car"))
	os.WriteFile(filepath.Join(src, "a.ldx"), []byte("own"), 0o644)
	p, err := s.PlanRestore("ace")
	if err != nil || p.Files != 2 || p.Bytes != 10 || p.To != src {
		t.Fatal(p, err)
	}
	busy = true
	if s.StartRestore("ace") == nil {
		t.Error("restored while driving")
	}
	busy, active = false, true
	if s.StartRestore("ace") == nil {
		t.Error("restored while recording")
	}
	active = false
	if err := s.StartRestore("ace"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && s.Progress().Running; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if e := s.Progress().Error; e != "" {
		t.Error(e)
	}
	for name, want := range map[string]string{"a.ld": "lap a", "car/b.ld": "lap b", "a.ldx": "own"} {
		st, _ := os.Stat(filepath.Join(src, name))
		if b, _ := os.ReadFile(filepath.Join(src, filepath.FromSlash(name))); string(b) != want || st == nil {
			t.Errorf("%s: %q", name, b)
		}
	}
	if st, _ := os.Stat(filepath.Join(src, "a.ld")); st == nil || time.Since(st.ModTime()) < 30*time.Minute {
		t.Error("the file date changed")
	}
	// never a file that is there, also when it is different
	os.WriteFile(filepath.Join(src, "a.ld"), []byte("changed by the game"), 0o644)
	if p, _ := s.PlanRestore("ace"); p.Files != 0 {
		t.Error("would replace a file")
	}
	if err := copyNew(filepath.Join(src, "car", "b.ld"), filepath.Join(src, "a.ld")); !os.IsExist(err) {
		t.Error("replaced:", err)
	}
	if err := s.StartRestore("f1"); err == nil {
		t.Error("an unknown game")
	}
}

// A restore that was cut off (power loss) must not leave a file the game or the next backup takes for a whole one.
func TestHalfRestoredFile(t *testing.T) {
	s, _, folder := newStore(t)
	src := t.TempDir()
	old(t, filepath.Join(src, "a.ld"), "a whole lap")
	s.Telemetry = func() []GameDir { return []GameDir{{Game: "ace", Dir: src}} }
	s.SetTelemetry("ace", true)
	s.CopyTelemetry()
	copied := filepath.Join(dir(folder), gameTelemetry, "ace", "a.ld")

	// the game's file was damaged and is shorter now: the whole copy stays
	old(t, filepath.Join(src, "a.ld"), "a who")
	s.CopyTelemetry()
	if b, _ := os.ReadFile(copied); string(b) != "a whole lap" {
		t.Fatalf("the copy was replaced by the damaged file: %q", b)
	}
	if g := s.Games(); len(g) != 1 || g[0].Saved != 1 {
		t.Errorf("%+v", g)
	}

	// an unfinished restore only leaves a .setupman-part, which nothing reads, and the next restore works
	os.Remove(filepath.Join(src, "a.ld"))
	os.WriteFile(filepath.Join(src, "a.ld"+partExt), []byte("a wh"), 0o644)
	if p, err := s.PlanRestore("ace"); err != nil || p.Files != 1 {
		t.Fatal(p, err)
	}
	if err := s.StartRestore("ace"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && s.Progress().Running; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "a.ld")); string(b) != "a whole lap" {
		t.Errorf("restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(src, "a.ld"+partExt)); err == nil {
		t.Error("the unfinished file is still there")
	}

	// a file that came back meanwhile is not replaced
	os.WriteFile(filepath.Join(src, "b.ld"), []byte("the game's"), 0o644)
	if err := moveNew(filepath.Join(src, "a.ld"), filepath.Join(src, "b.ld")); err == nil {
		t.Error("a file was replaced")
	}
	if b, _ := os.ReadFile(filepath.Join(src, "b.ld")); string(b) != "the game's" {
		t.Errorf("%q", b)
	}
}

// SetupMan's own recordings of a game that writes files of its own (D-328) have their own folder in the backup and
// go back to SetupMan's folder, never to the game's.
func TestOwnRecordingsBackup(t *testing.T) {
	s, _, folder := newStore(t)
	src, own := t.TempDir(), t.TempDir()
	old(t, filepath.Join(src, "a.ld"), "the game's")
	old(t, filepath.Join(own, "r.ld"), "SetupMan's")
	s.Telemetry = func() []GameDir { return []GameDir{{Game: "ace", Dir: src, Own: own}} }
	s.SetTelemetry("ace", true)
	s.CopyTelemetry()
	if b, _ := os.ReadFile(filepath.Join(dir(folder), gameTelemetry, "ace"+ownSuffix, "r.ld")); string(b) != "SetupMan's" {
		t.Fatalf("own recording in the backup: %q", b)
	}
	if g := s.Games(); len(g) != 1 || g[0].Files != 2 || g[0].Saved != 2 {
		t.Errorf("%+v", g)
	}
	os.Remove(filepath.Join(own, "r.ld"))
	if p, err := s.PlanRestore("ace"); err != nil || p.Files != 1 {
		t.Fatal(p, err)
	}
	if err := s.StartRestore("ace"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && s.Progress().Running; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if b, _ := os.ReadFile(filepath.Join(own, "r.ld")); string(b) != "SetupMan's" {
		t.Errorf("restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(src, "r.ld")); err == nil {
		t.Error("put in the game's folder")
	}
}

// Without the game's own folder (AC EVO 0.10 writes none), SetupMan's recordings are still copied and restored.
func TestOwnRecordingsWithoutGameFolder(t *testing.T) {
	s, _, _ := newStore(t)
	own := t.TempDir()
	old(t, filepath.Join(own, "r.ld"), "SetupMan's")
	s.Telemetry = func() []GameDir { return []GameDir{{Game: "ace", Own: own}} }
	s.SetTelemetry("ace", true)
	s.CopyTelemetry()
	os.Remove(filepath.Join(own, "r.ld"))
	if p, err := s.PlanRestore("ace"); err != nil || p.Files != 1 || p.To != own {
		t.Fatal(p, err)
	}
}
