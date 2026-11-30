package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/store"
	"setupman/internal/telemetry"
)

// Deleting a session's telemetry (issue #5): only to the Recycle Bin, only the files the user saw, kept laps
// first, and nothing is deleted when anything is wrong.
func TestDeleteTelemetry(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "bin")
	os.MkdirAll(bin, 0o755)
	old := recycleFiles
	defer func() { recycleFiles = old }()
	var fail error
	recycleFiles = func(paths []string) error {
		if fail != nil {
			return fail
		}
		for _, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			os.WriteFile(filepath.Join(bin, filepath.Base(p)), b, 0o644)
			os.Remove(p)
		}
		return nil
	}
	g := &motecGame{tele: dir}
	g.installed, g.folder, g.live = true, setupFolder(t), game.LiveNotDriving
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	l.TelemetryDir = t.TempDir()
	file := filepath.Join(dir, "Spa-ferrari_296_gt3-3-2026.11.29-13.35.35.ld")
	writeLD(t, file)
	os.WriteFile(strings.TrimSuffix(file, ".ld")+".ldx", []byte("<x/>"), 0o644)
	other := filepath.Join(dir, "Monza-ferrari_296_gt3-3-2026.11.28-13.35.35.ld")
	writeLD(t, other)
	past := time.Now().Add(-time.Hour)
	os.Chtimes(file, past, past)
	os.Chtimes(other, past, past)
	l.Apply()
	l.teleSync("acc")
	fs, err := l.db.TelemetryFiles("acc", "ferrari_296_gt3", "spa")
	if err != nil || len(fs) != 1 {
		t.Fatal(fs, err)
	}
	id := fs[0].ID
	name := filepath.Base(file)
	// the test laps are only seconds long: give them a full lap's length
	if _, err := l.db.ExecForTest(`UPDATE telemetry_laps SET dist_m = 500, full = complete WHERE file_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	p, err := l.TelemetryDeletePlan(id)
	if err != nil || len(p.Files) != 1 || p.Files[0].Name != name || !p.CanKeep || len(p.Laps) != 3 {
		t.Fatalf("plan: %+v %v", p, err)
	}
	keep := []TeleRef{{FileID: id, N: 1}, {FileID: id, N: 3}}
	l.db.SetTelemetryLapNote(id, 3, "nice lap")
	l.db.SetTelemetryReference(id, 1, true)

	stays := func(when string) {
		t.Helper()
		if !fileIs(file) || !fileIs(strings.TrimSuffix(file, ".ld")+".ldx") {
			t.Fatalf("deleted: %s", when)
		}
		if left, _ := filepath.Glob(filepath.Join(l.TelemetryDir, "kept", "acc", "*")); len(left) != 0 {
			t.Fatalf("%s: kept files were left: %v", when, left)
		}
		if all, _ := l.db.TelemetryFiles("acc", "ferrari_296_gt3", "spa"); len(all) != 1 {
			t.Fatalf("%s: %d files in the index", when, len(all))
		}
	}
	for when, names := range map[string][]string{"no files named": nil, "another file": {filepath.Base(other)}, "one too many": {name, filepath.Base(other)}} {
		if _, err := l.DeleteTelemetry(id, names, keep); err == nil {
			t.Errorf("accepted: %s", when)
		}
		stays(when)
	}
	if _, err := l.DeleteTelemetry(id, []string{name}, []TeleRef{{FileID: id, N: 1}, {FileID: id, N: 0}}); err == nil {
		t.Error("the out-lap can't be kept")
	}
	stays("a lap that can't be kept")
	fail = errors.New("no bin")
	if _, err := l.DeleteTelemetry(id, []string{name}, keep); err == nil {
		t.Error("no Recycle Bin, no error")
	}
	stays("the Recycle Bin refused")
	fail = nil
	g.mu.Lock()
	g.live = game.LiveDriving
	g.mu.Unlock()
	l.checkLive()
	if _, err := l.DeleteTelemetry(id, []string{name}, keep); err == nil {
		t.Error("deleted while driving")
	}
	g.mu.Lock()
	g.live = game.LiveNotDriving
	g.mu.Unlock()
	l.checkLive()
	stays("driving")
	os.Chtimes(file, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute)) // the game saved it again
	if _, err := l.DeleteTelemetry(id, []string{name}, keep); err == nil {
		t.Error("a changed file was deleted")
	}
	stays("a changed file")
	os.Chtimes(file, past, past)

	n, err := l.DeleteTelemetry(id, []string{name}, keep)
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if fileIs(file) || !fileIs(filepath.Join(bin, name)) || !fileIs(filepath.Join(bin, strings.TrimSuffix(name, ".ld")+".ldx")) || !fileIs(other) {
		t.Error("the files are not in the bin, or another session's file is")
	}
	now, _ := l.db.TelemetryFiles("acc", "ferrari_296_gt3", "spa")
	if len(now) != 2 {
		t.Fatalf("two kept runs expected: %+v", now)
	}
	times, note, refs := map[int]bool{}, false, 0
	for _, f := range now {
		if !strings.HasPrefix(f.Name, keptPrefix) {
			t.Errorf("%s is not a kept file", f.Name)
		}
		lf, err := l.teleOpen(&f)
		if err != nil {
			t.Fatal(err)
		}
		lf.Close()
		ls, _ := l.db.TelemetryLaps(f.ID)
		times[ls[1].LapMs] = true
		note = note || ls[1].Note == "nice lap"
		if want := map[int]int{3000: 1, 3200: 3}[ls[1].LapMs]; ls[1].Lap != want {
			t.Errorf("lap of %d ms is called lap %d, want %d", ls[1].LapMs, ls[1].Lap, want)
		}
		if ls[1].Reference {
			refs++
		}
	}
	if !times[3000] || !times[3200] || !note || refs != 1 {
		t.Errorf("kept laps %v note %v references %d", times, note, refs)
	}
	l.teleSync("acc") // a later check must not see the kept files as gone
	if again, _ := l.db.TelemetryFiles("acc", "ferrari_296_gt3", "spa"); len(again) != 2 {
		t.Errorf("kept files lost: %+v", again)
	}
	// a kept lap can be deleted too
	k := now[0]
	if _, err := l.DeleteTelemetry(k.ID, []string{k.Name}, nil); err != nil {
		t.Fatal(err)
	}
	if again, _ := l.db.TelemetryFiles("acc", "ferrari_296_gt3", "spa"); len(again) != 1 {
		t.Errorf("a kept file could not be deleted: %+v", again)
	}
}

// A kept folder that can't be used ends in an error, not in an endless search for a name (review 2026-11-30).
func TestKeepNameTooLong(t *testing.T) {
	dir := t.TempDir()
	writeLD(t, filepath.Join(dir, "a.ld"))
	g := &motecGame{tele: dir}
	g.installed, g.folder = true, setupFolder(t)
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	l.TelemetryDir = t.TempDir()
	l.Apply()
	done := make(chan error, 1)
	go func() {
		_, err := l.keepRun(t.TempDir(), store.TeleFile{Game: "acc", Name: "a.ld", Car: strings.Repeat("c", 300), Track: "spa"}, []store.TeleLap{{N: 1, LapMs: 3000}})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still searching for a name")
	}
}

// Dashes in a mod's car or track id survive a data pack (review 2026-11-30).
func TestPackNameWithDash(t *testing.T) {
	name := recordName("my-track", "abc_gt3-evo", 2, time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local))
	track, car, _, ok := telemetry.ParseName(name)
	if !ok || track != "my-track" || car != "abc_gt3-evo" {
		t.Errorf("%s: %q %q %v", name, track, car, ok)
	}
}
