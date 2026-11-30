package library

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/folderbackup"
	"setupman/internal/game"
)

// saveGame is a fake game that keeps its setups in one save file: here, setup "a"'s file content.
type saveGame struct {
	fakeGame
	fail, running bool
}

func (g *saveGame) StartedAt() (time.Time, bool) { return time.Now(), g.running }

func (g *saveGame) ReadOnlyReason() string { return "one save file" }
func (g *saveGame) SaveFileName() string   { return "save.dat" }
func (g *saveGame) ReplaceInSave(save, old, changed []byte) ([]byte, error) {
	if g.fail || bytes.Count(save, old) != 1 {
		return nil, errors.New("not safe")
	}
	return bytes.Replace(save, old, changed, 1), nil
}

// Writing into a save file (Q-PA2): only with the game closed, after a backup, and only when it is safe.
func TestWriteSave(t *testing.T) {
	folder := setupFolder(t)
	g := &saveGame{}
	g.installed, g.folder, g.live = true, folder, game.LiveUnknown
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	l.Backups = &folderbackup.Store{Dir: filepath.Join(t.TempDir(), "backups")}
	l.Apply()
	td, _ := l.Track("acc", "ferrari_296_gt3", "spa")
	id := td.SetupIDs[0]
	s, _ := l.db.Setup(id)
	old, _ := l.db.Version(s.DiskVersionID)
	file := filepath.Join(folder, "save.dat")
	start := append(append([]byte("head "), old.Content...), " tail"...)
	if err := os.WriteFile(file, start, 0o644); err != nil {
		t.Fatal(err)
	}
	unchanged := func(when string) {
		t.Helper()
		if b, _ := os.ReadFile(file); !bytes.Equal(b, start) {
			t.Fatalf("the save file changed: %s", when)
		}
	}
	if _, err := l.WriteSave(id); err == nil {
		t.Error("nothing to write, no error")
	}
	if _, err := l.EditSetup(id, map[string]string{"basicSetup.strategy.fuel": "60"}, "New one"); err == nil {
		t.Error("a new setup can't be made in a save file")
	}
	if _, err := l.EditSetup(id, map[string]string{"basicSetup.strategy.fuel": "60"}, ""); err != nil {
		t.Fatal(err)
	}
	unchanged("an edit alone only goes to the library")

	g.live = game.LiveNotDriving
	if _, err := l.WriteSave(id); err == nil {
		t.Error("written while the game runs")
	}
	g.live, g.running = game.LiveUnknown, true
	if _, err := l.WriteSave(id); err == nil {
		t.Error("written although Windows says the game runs")
	}
	g.running, g.fail = false, true
	if _, err := l.WriteSave(id); err == nil {
		t.Error("written although it was not safe")
	}
	g.fail = false
	b := l.Backups
	l.Backups = nil
	if _, err := l.WriteSave(id); err == nil {
		t.Error("written without a backup")
	}
	l.Backups = b
	unchanged("a refused write")
	before, _ := l.Backups.List("acc")

	v, _ := l.db.LatestVersion(id) // (the fake game's scan reads a.json, not the save file, and adds a version afterwards)
	res, err := l.WriteSave(id)
	if err != nil {
		t.Fatal(err)
	}
	want := append(append([]byte("head "), v.Content...), " tail"...)
	if now, _ := os.ReadFile(file); !bytes.Equal(now, want) || res.VersionID != v.ID {
		t.Errorf("the save file doesn't hold the new version")
	}
	list, _ := l.Backups.List("acc")
	if len(list) != len(before)+1 || list[0].Reason != folderbackup.ReasonWriteSave {
		t.Errorf("backups: %+v", list)
	}
	if left, _ := filepath.Glob(filepath.Join(folder, ".setupman-*")); len(left) != 0 {
		t.Errorf("a temporary file was left: %v", left)
	}
}
