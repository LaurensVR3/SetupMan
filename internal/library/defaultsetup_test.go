package library

import (
	"testing"

	"setupman/internal/game"
)

// cacherGame keeps its setups in memory, as ACC does: the car's values decide, not the files (D-149).
type cacherGame struct{ *fakeGame }

func (cacherGame) CachesSetups() bool { return true }

// Issue #14 (D-329): a car with no setups on the track is driven with the game's default setup; in a game that keeps
// setups in memory (ACC), a session none of the user's setups fits stays unknown (it may be a changed own setup).
func TestDefaultSetup(t *testing.T) {
	folder := setupFolder(t) // a and b: 30 L, TC 4, ABS 3, map 1
	fg := &fakeGame{installed: true, folder: folder}
	g := cacherGame{fg}
	l, _ := newLib(t, fg)
	l.games = []game.Game{g}
	l.Apply()
	known := game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "spa", Fuel: 62, TC: 9, ABS: 9, Map: 5,
		PitMenuKnown: true, PitFuel: 62}

	// values unknown yet (placeholders while the session loads): nothing is said
	unknown := known
	unknown.Fuel, unknown.PitMenuKnown = 0, false
	l.feedTelemetry(g, unknown, true)
	if rec := l.Recording(); !rec.Active || rec.DefaultSetup {
		t.Fatalf("default without the car's values: %+v", rec)
	}
	// none of a and b fits: in a game that keeps setups in memory, that may be a changed own setup: unknown
	l.feedTelemetry(g, known, true)
	rec := l.Recording()
	if rec.SetupID != 0 || rec.DefaultSetup {
		t.Fatalf("own setups, none fits: want unknown, got %+v", rec)
	}

	// a car with no setups on this track: the default setup, and its laps are summed up on the track page
	other := known
	other.Car, other.Session = "porsche_992_gt3_r", "race"
	l.feedTelemetry(g, other, true)
	rec = l.Recording()
	if !rec.DefaultSetup {
		t.Fatalf("no setups at all: %+v", rec)
	}
	if _, err := l.db.ExecForTest(`INSERT INTO laps (session_id, at, lap_ms, valid, pit) VALUES (?, 0, 138000, 1, 0)`, rec.SessionID); err != nil {
		t.Fatal(err)
	}
	d, err := l.DefaultSetup("acc", "porsche_992_gt3_r", "spa")
	if err != nil || len(d.Sessions) != 1 || d.Stats.BestMs != 138000 {
		t.Fatalf("default setup laps: %+v %v", d, err)
	}

	// the user says it was another setup: SetupMan doesn't say default again in this session
	if err := l.SetSessionSetup(rec.SessionID, 0); err != nil {
		t.Fatal(err)
	}
	l.feedTelemetry(g, other, true)
	if rec := l.Recording(); rec.DefaultSetup {
		t.Fatalf("default again after the user's choice: %+v", rec)
	}
}
