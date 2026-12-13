package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/game"
)

// bothGame writes telemetry files of its own and SetupMan records it as well (ACC, AC EVO, D-328).
type bothGame struct {
	motecGame
}

func (g *bothGame) RecordChannels() []game.ExtraChannel {
	return []game.ExtraChannel{{Name: "TIME", Unit: "s"}}
}
func (g *bothGame) OpenRecord() (game.ExtraReader, error) { return nil, os.ErrNotExist }

// SetupMan's own recordings of a game that writes files of its own are indexed next to them ("rec/…"), the game's
// folder stays the one shown and watched, and a recording is hidden once a file of the game's own has its session.
func TestOwnRecordingNextToGameFiles(t *testing.T) {
	dir := t.TempDir()
	g := &bothGame{motecGame{tele: dir}}
	g.installed, g.folder, g.live = true, setupFolder(t), game.LiveNotDriving
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	l.TelemetryDir = t.TempDir()
	own := filepath.Join(dir, "Spa-ferrari_296_gt3-3-2026.11.29-13.35.35.ld")
	writeLD(t, own)
	rec := filepath.Join(l.recordFolder("acc"), "Spa-ferrari_296_gt3-3-2026.11.29-13.35.36.ld")
	os.MkdirAll(filepath.Dir(rec), 0o755)
	writeLD(t, rec)
	past := time.Now().Add(-time.Hour)
	os.Chtimes(own, past, past)
	os.Chtimes(rec, past, past)
	l.Apply()
	if onlyRecorded(g) || l.teleFolder(g) != dir {
		t.Fatalf("the game's own folder stays in use: %q", l.teleFolder(g))
	}
	l.teleSync("acc")

	fs, err := l.db.TelemetryFiles("acc", "ferrari_296_gt3", "spa")
	if err != nil || len(fs) != 2 {
		t.Fatalf("both files expected: %+v %v", fs, err)
	}
	var ownID, recID int64
	for _, f := range fs {
		switch f.Name {
		case filepath.Base(own):
			ownID = f.ID
		case "rec/" + filepath.Base(rec):
			recID = f.ID
		}
		if f.KeptBy != 0 {
			t.Fatalf("a recording is a session of its own, not another save: %+v", f)
		}
	}
	if ownID == 0 || recID == 0 {
		t.Fatalf("names: %+v", fs)
	}
	if p := l.telePath(&fs[0]); p != own && p != rec {
		t.Fatalf("path: %s", p)
	}
	for _, f := range fs {
		if f.ID == recID && l.telePath(&f) != rec {
			t.Fatalf("recording's path: %s", l.telePath(&f))
		}
	}
	dirs := l.TelemetryDirs()
	if len(dirs) != 1 || dirs[0].Dir != dir || dirs[0].Own != l.recordFolder("acc") {
		t.Fatalf("backup folders: %+v", dirs)
	}

	// the game's file has a full lap of the session the recording is linked to: the recording is hidden
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := l.db.ExecForTest(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO sessions (id, game, car, track, started_at) VALUES (7, 'acc', 'ferrari_296_gt3', 'spa', 0)`)
	must(`INSERT INTO laps (id, session_id, at, lap_ms, valid, pit) VALUES (70, 7, 0, 3100, 1, 0)`)
	must(`UPDATE telemetry_files SET session_id = 7 WHERE id = ?`, recID)
	if err := l.db.RefreshTelemetryCovered("acc"); err != nil {
		t.Fatal(err)
	}
	if fs, _ := l.db.TelemetryFiles("acc", "", ""); len(fs) != 2 {
		t.Fatalf("not covered yet: %+v", fs)
	}
	must(`UPDATE telemetry_laps SET lap_id = 70, full = 1 WHERE file_id = ? AND n = 2`, ownID)
	if err := l.db.RefreshTelemetryCovered("acc"); err != nil {
		t.Fatal(err)
	}
	if fs, _ := l.db.TelemetryFiles("acc", "", ""); len(fs) != 1 || fs[0].ID != ownID {
		t.Fatalf("the recording is hidden: %+v", fs)
	}
	// deleting the session's telemetry takes the hidden recording along, or it would show up again
	p, err := l.TelemetryDeletePlan(ownID)
	if err != nil || len(p.Files) != 2 {
		t.Fatalf("plan: %+v %v", p, err)
	}
}
