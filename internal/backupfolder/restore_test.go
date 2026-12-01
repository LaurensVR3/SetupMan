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
