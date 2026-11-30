package library

import (
	"os"
	"path/filepath"
	"testing"

	"setupman/internal/game"
)

// A setup driven on another track (Q-AC1): offered when the track has none, its laps are kept per
// track, and a copy for the track takes the laps driven there along.
func TestSetupFromOtherTrack(t *testing.T) {
	folder := setupFolder(t) // ferrari_296_gt3/Spa/{a,b}.json
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, _ := newLib(t, g)
	l.Apply()
	drive := func(track string, laps, ms int, inPit bool) {
		l.feedTelemetry(g, game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: track, CompletedLaps: laps, LastLapMs: ms,
			InPit: inPit, PitLaneKnown: true, InPitLane: inPit, ValidKnown: true, ValidLap: true, Fuel: 30 - float64(laps)*3, TC: 4, ABS: 3, Map: 1}, true)
	}
	td, _ := l.Track("acc", "ferrari_296_gt3", "spa")
	a := td.SetupIDs[0]

	drive("monza", 0, 0, true)
	drive("monza", 0, 0, false)
	rec := l.Recording()
	if rec.SetupID != 0 || len(rec.Choices) != 2 || rec.Choices[0].Track != "Spa-Francorchamps" {
		t.Fatalf("expected the two Spa setups to choose from, none picked: %+v", rec)
	}
	if err := l.SetRecordingSetup(a); err != nil {
		t.Fatal(err)
	}
	drive("monza", 1, 120000, false)
	drive("monza", 2, 110000, false)
	drive("spa", 0, 0, true)
	drive("spa", 0, 0, false)
	if c := l.Recording().Choices; len(c) != 2 || c[0].Track != "" {
		t.Fatalf("at Spa the setups are this track's: %+v", c)
	}
	if err := l.SetRecordingSetup(a); err != nil {
		t.Fatal(err)
	}
	drive("spa", 1, 150000, false)
	drive("spa", 2, 140000, false)

	st, err := l.SetupLapTimes(a)
	if err != nil || st.Track != "spa" || st.Overall.Laps != 2 || st.Overall.BestMs != 140000 || len(st.Sessions) != 1 || len(st.Tracks) != 2 || st.CanCopy {
		t.Fatalf("own track: %+v %v", st, err)
	}
	mo, err := l.SetupLapTimesOn(a, "monza")
	if err != nil || mo.Overall.Laps != 2 || mo.Overall.BestMs != 110000 || !mo.CanCopy {
		t.Fatalf("other track: %+v %v", mo, err)
	}

	if _, err := l.CopySetupToTrack(a, "spa"); err == nil {
		t.Error("copied to its own track")
	}
	if _, err := l.CopySetupToTrack(a, "imola"); err == nil {
		t.Error("copied to a track it was not driven on")
	}
	res, err := l.CopySetupToTrack(a, "monza")
	if err != nil || res.InGameFolder {
		t.Fatalf("copy: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "ferrari_296_gt3", "monza")); err == nil {
		t.Error("written in the game folder without folder management")
	}
	n, err := l.SetupLapTimes(res.SetupID)
	if err != nil || n.Track != "monza" || n.Overall.Laps != 2 || len(n.Sessions) != 1 || n.Sessions[0].SetupID != res.SetupID {
		t.Fatalf("the copy's laps: %+v %v", n, err)
	}
	if st, _ = l.SetupLapTimes(a); st.Overall.Laps != 2 || len(st.Tracks) != 1 {
		t.Errorf("the original keeps its Spa laps only: %+v", st)
	}
	if again, err := l.CopySetupToTrack(a, "monza"); err == nil {
		t.Errorf("copied twice: %+v", again)
	}
}

// AC reports a default 30 L before the real fuel, and names a new session a moment before it resets
// its lap counter (rig 2026-11-28).
func TestRecorderSettling(t *testing.T) {
	folder := setupFolder(t)
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, _ := newLib(t, g)
	l.Apply()
	feed := func(kind string, laps, ms int, fuel float64, inPit bool) {
		l.feedTelemetry(g, game.Telemetry{Live: true, Session: kind, Car: "ferrari_296_gt3", Track: "spa", CompletedLaps: laps, LastLapMs: ms,
			InPit: inPit, PitLaneKnown: true, InPitLane: inPit, Fuel: fuel}, true)
	}
	feed("qualifying", 0, 0, 30, true) // placeholder
	feed("qualifying", 0, 0, 9, true)
	feed("qualifying", 0, 0, 8.9, false)
	feed("qualifying", 1, 121000, 7.6, false)
	laps, _ := l.db.LapsForSession(1)
	if len(laps) != 1 || laps[0].FuelUsed < 1.2 || laps[0].FuelUsed > 1.5 {
		t.Fatalf("first lap: %+v, want about 1.4 L", laps)
	}
	feed("race", 1, 0, 9, false)  // named, not reset yet
	feed("race", 0, 0, 19, false) // the same race
	if s, _ := l.db.Session(3); s != nil {
		t.Fatalf("a second race session was made: %+v", s)
	}
	feed("race", 1, 109000, 17.4, false)
	laps, _ = l.db.LapsForSession(2)
	if len(laps) != 1 || laps[0].LapMs != 109000 || laps[0].FuelUsed < 1.5 || laps[0].FuelUsed > 1.7 {
		t.Errorf("race lap 1: %+v", laps)
	}
	feed("race", 0, 0, 19, false) // restarted after a lap: a new session
	if s, _ := l.db.Session(3); s == nil {
		t.Error("a restarted race is a new session")
	}
}
