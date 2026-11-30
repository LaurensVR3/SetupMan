package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/game"
)

// A new telemetry file is read shortly after the game wrote it (Q-TL24): a file that is too new is
// looked at again by itself, and so is one caught half written, without another folder change.
func TestTelemetryReadSoon(t *testing.T) {
	d, b, y := teleDebounce, teleBusyFile, teleYoungFile
	teleDebounce, teleBusyFile, teleYoungFile = 50*time.Millisecond, 600*time.Millisecond, 10*time.Second
	t.Cleanup(func() { teleDebounce, teleBusyFile, teleYoungFile = d, b, y }) // runs after the library has stopped
	dir := t.TempDir()
	g := &motecGame{tele: dir}
	g.installed, g.folder, g.live = true, setupFolder(t), game.LiveNotDriving
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	t.Cleanup(func() { time.Sleep(100 * time.Millisecond) }) // lets the last sync finish before the library closes

	// Without a watcher: only the sync's own retry can find the files.
	l.Apply()
	tl := l.tele()
	tl.mu.Lock()
	stop := tl.states["acc"].stopWatch
	tl.states["acc"].stopWatch = nil
	tl.mu.Unlock()
	if stop != nil {
		stop()
	}
	count := func() int {
		k, err := l.db.TelemetryKnown("acc")
		if err != nil {
			t.Fatal(err)
		}
		return len(k)
	}

	name := "Spa-ferrari_296_gt3-3-2026.11.29-13.35.35.ld"
	writeLD(t, filepath.Join(dir, name))
	l.teleSync("acc")
	if n := count(); n != 0 {
		t.Fatalf("a file written this moment was read: %d", n)
	}
	waitFor(t, "the new file", func() bool { return count() == 1 })

	// Half written: not readable yet, then complete with the same date.
	full, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(dir, "Spa-ferrari_296_gt3-3-2026.11.29-13.45.04.ld")
	old := time.Now().Add(-2 * time.Second)
	os.WriteFile(part, full[:200], 0o644)
	os.Chtimes(part, old, old)
	l.teleSync("acc")
	if n := count(); n != 1 {
		t.Fatalf("a half written file was stored: %d", n)
	}
	os.WriteFile(part, full, 0o644)
	os.Chtimes(part, old, old)
	waitFor(t, "the completed file", func() bool { return count() == 2 })
}
