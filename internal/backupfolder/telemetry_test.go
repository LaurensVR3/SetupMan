package backupfolder

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"setupman/internal/folderbackup"
)

func old(t *testing.T, p, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	os.Chtimes(p, at, at)
}

func TestCopyTelemetry(t *testing.T) {
	s, _, folder := newStore(t)
	src := t.TempDir()
	old(t, filepath.Join(src, "a.ld"), "lap a")
	old(t, filepath.Join(src, "sub", "b.LD"), "lap b")
	old(t, filepath.Join(src, "sub", "b.ldx"), "x")
	old(t, filepath.Join(src, "notes.txt"), "not telemetry")
	if err := os.WriteFile(filepath.Join(src, "new.ld"), []byte("being written"), 0o644); err != nil {
		t.Fatal(err)
	}
	active, busy := false, false
	s.Busy = func() bool { return busy }
	s.Telemetry = func() []GameDir {
		return []GameDir{{Game: "acc", Dir: src, Active: active}, {Game: "ac", Dir: t.TempDir()}}
	}
	to := filepath.Join(s.Dir(), gameTelemetry, "acc")

	s.CopyTelemetry() // nothing is switched on
	if _, err := os.Stat(to); err == nil {
		t.Fatal("copied without the switch")
	}
	if s.SetTelemetry("f1", true) == nil {
		t.Error("an unknown game was accepted")
	}
	if err := s.SetTelemetry("acc", true); err != nil {
		t.Fatal(err)
	}
	for _, no := range []*bool{&active, &busy} {
		*no = true
		s.CopyTelemetry()
		*no = false
		if _, err := os.Stat(to); err == nil {
			t.Fatal("copied while driving or recording")
		}
	}
	s.CopyTelemetry()
	if got := len(teleFiles(to)); got != 3 {
		t.Errorf("%d files copied, want 3 (the new one waits, the text file is not telemetry)", got)
	}
	g := s.Games()[0]
	if !g.On || g.Files != 4 || g.Saved != 3 || g.Extra != 2 {
		t.Errorf("%+v", g)
	}
	// deleted in the game's folder: the copy stays, also with the switch off and after choosing the folder again
	os.Remove(filepath.Join(src, "a.ld"))
	s.SetTelemetry("acc", false)
	s.SetFolder(folder)
	s.CopyTelemetry()
	if b, _ := os.ReadFile(filepath.Join(to, "a.ld")); string(b) != "lap a" {
		t.Error("the copy is gone")
	}
	s.SetTelemetry("acc", true)
	s.SetFolder(folder)
	if !s.Load().Telemetry["acc"] {
		t.Error("the switch was forgotten")
	}
	s.Forbidden = func() []string { return []string{folder} }
	s.CopyTelemetry()
	if s.Progress().Error == "" || s.Progress().Running {
		t.Errorf("%+v", s.Progress())
	}
}

func TestEarlierBackupsMove(t *testing.T) {
	s, db, folder := newStore(t)
	game := t.TempDir()
	os.WriteFile(filepath.Join(game, "a.json"), []byte("{}"), 0o644)
	fb := &folderbackup.Store{Dir: filepath.Join(s.DataDir, "backups")}
	fs, err := fb.Create("acc", game, "x")
	if err != nil {
		t.Fatal(err)
	}
	full, err := s.Full.Create("old", db, nil) // on this PC: with the PIN
	if err != nil {
		t.Fatal(err)
	}
	// a damaged one stays where it is
	bad := filepath.Join(s.DataDir, "full-backups", "2020-01-01_000000.zip")
	os.WriteFile(bad, []byte("damaged"), 0o644)

	fb.Folder, s.Full.Folder = s.Usable, s.Usable
	s.Earlier = []func() (int, error){s.Full.MoveLocal, fb.MoveLocal}
	os.RemoveAll(folder) // away: nothing moves
	s.Run(false)
	if _, err := os.Stat(filepath.Join(s.DataDir, "full-backups", full.ID+".zip")); err != nil {
		t.Fatal("moved to a missing folder")
	}
	os.Mkdir(folder, 0o755)
	if _, err := s.Run(false); err != nil {
		t.Fatal(err)
	}
	if p := s.Full.Path(full.ID); !strings.HasPrefix(p, folder) {
		t.Error("full backup not moved:", p)
	}
	if p := fb.Path("acc", fs.ID); !strings.HasPrefix(p, folder) {
		t.Error("setups folder backup not moved:", p)
	}
	for _, p := range []string{filepath.Join(s.DataDir, "full-backups", full.ID+".zip"), filepath.Join(s.DataDir, "backups", "acc", fs.ID+".zip")} {
		if _, err := os.Stat(p); err == nil {
			t.Error("still on this PC:", p)
		}
	}
	if _, err := os.Stat(bad); err != nil {
		t.Error("the damaged one is gone")
	}
	zr, err := zip.OpenReader(s.Full.Path(full.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "settings.json" && (strings.Contains(string(b), "123456") || strings.Contains(string(b), "TOK") || strings.Contains(string(b), "KEY-1")) {
			t.Error("secrets moved into the backup folder")
		}
	}
	zr.Close()
	// still restorable, with this PC's own PIN
	if err := s.Full.ScheduleRestore(full.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := fb.List("acc"); len(list) != 1 {
		t.Error("setups folder backups listed:", len(list))
	}
	db.Close()
	if ok, err := s.Full.ApplyPending(func() error { return nil }, filepath.Join(s.DataDir, "backups")); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.DataDir, "settings.json")); !strings.Contains(string(b), "123456") {
		t.Errorf("settings: %s", b)
	}
}
