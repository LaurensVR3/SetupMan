package library

import (
	"fmt"
	"testing"

	"setupman/internal/game"
	"setupman/internal/store"
)

// A race: out-lap from the grid, three laps (one invalid), in-lap, out-lap, two laps, a stop with
// the timing line in the pit lane, one last lap.
func TestSessionStints(t *testing.T) {
	lap := func(ms int, valid, pit bool, fuel float64, p float64) store.Lap {
		l := store.Lap{LapMs: ms, Valid: valid, Pit: pit, FuelUsed: fuel}
		if p > 0 {
			l.Pressures, l.HasPressures = [4]float64{p, p, p + 1, p + 1}, true
		}
		return l
	}
	laps := []store.Lap{
		lap(120000, true, true, 3.2, 26.0),   // 1 out-lap
		lap(105000, true, false, 3.0, 26.8),  // 2
		lap(104000, false, false, 3.0, 27.0), // 3 invalid
		lap(106000, true, false, 3.0, 27.2),  // 4
		lap(130000, true, true, 2.0, 27.0),   // 5 in-lap
		lap(125000, true, true, 0, 26.0),     // 6 out-lap (refuelled: fuel unknown)
		lap(104500, true, false, 3.0, 26.9),  // 7
		lap(104800, true, false, 3.0, 27.1),  // 8
		lap(150000, true, true, 0, 26.5),     // 9 stop in one lap
		lap(105500, true, false, 3.0, 27.0),  // 10
	}
	rows := lapRows(laps, map[int64]int{})
	kinds := ""
	for _, r := range rows {
		k := r.Kind
		if k == "" {
			k = "-"
		}
		kinds += k + " "
	}
	if want := "out - - - in out - - stop - "; kinds != want {
		t.Errorf("kinds %q, want %q", kinds, want)
	}
	if !rows[6].Best || rows[2].Best { // 104.5 (lap 7); the invalid 104.0 doesn't count
		t.Errorf("best lap marked wrong")
	}
	st := stints(rows)
	if len(st) != 3 {
		t.Fatalf("stints: %+v", st)
	}
	if st[0].FromLap != 1 || st[0].ToLap != 5 || st[1].FromLap != 6 || st[1].ToLap != 9 || st[2].FromLap != 10 || st[2].ToLap != 10 {
		t.Errorf("stint laps: %d-%d %d-%d %d-%d", st[0].FromLap, st[0].ToLap, st[1].FromLap, st[1].ToLap, st[2].FromLap, st[2].ToLap)
	}
	if st[0].Clean != 2 || st[0].BestMs != 105000 || st[0].AvgMs != 105500 {
		t.Errorf("stint 1: %+v", st[0].LapStats)
	}
	if !st[0].HasPressures || st[0].Pressures[0] != 27 { // laps 2-4: (26.8 + 27.0 + 27.2) / 3
		t.Errorf("stint 1 pressures: %v", st[0].Pressures)
	}
	sum := summarize(laps)
	if sum.Laps != 10 || sum.Clean != 5 || sum.BestMs != 104500 || sum.ConsistencyMs == 0 || sum.FuelUsed < 23.19 || sum.FuelUsed > 23.21 {
		t.Errorf("summary: %+v", sum)
	}
}

// LMU practice at Monza (rig 2026-12-03, R-96): out-lap and three laps, back to the garage (that lap is not
// recorded), then out of the garage and straight into the pit lane. Guessed from the pit marks alone, the
// out-lap and in-lap of the second run looked like a pit stop; recorded, they are a stint of their own
// (D-276). A lap out of the pits and straight back in is a stint too.
func TestSessionRunsFromGarage(t *testing.T) {
	lap := func(ms int, pit bool, pits string) store.Lap {
		return store.Lap{LapMs: ms, Valid: !pit, Pit: pit, Pits: pits}
	}
	laps := []store.Lap{
		lap(121400, true, "out"),   // 1
		lap(100822, false, "none"), // 2
		lap(100475, false, "none"), // 3
		lap(110279, false, "none"), // 4, then the garage
		lap(121337, true, "out"),   // 5
		lap(116484, true, "in"),    // 6
		lap(140000, true, "outin"), // 7
		lap(101000, false, "none"), // 8: SetupMan started on track
	}
	rows := lapRows(laps, map[int64]int{})
	kinds := ""
	for _, r := range rows {
		k := r.Kind
		if k == "" {
			k = "-"
		}
		kinds += k + " "
	}
	if want := "out - - - out in outin - "; kinds != want {
		t.Errorf("kinds %q, want %q", kinds, want)
	}
	got := ""
	for _, s := range stints(rows) {
		got += fmt.Sprintf("%d-%d ", s.FromLap, s.ToLap)
	}
	if want := "1-4 5-6 7-7 8-8 "; got != want {
		t.Errorf("stints %q, want %q", got, want)
	}
	for _, c := range []struct {
		from, end, touched bool
		want               string
	}{{true, false, true, "out"}, {false, true, true, "in"}, {true, true, true, "outin"}, {false, false, true, "stop"}, {false, false, false, "none"}} {
		if got := lapPits(c.from, c.end, c.touched); got != c.want {
			t.Errorf("lapPits(%v, %v, %v) = %q, want %q", c.from, c.end, c.touched, got, c.want)
		}
	}
}

// The recorder stores where each lap began and ended (D-276): from the garage an out-lap and a lap, back to
// the garage (the game counts that lap without a time), out again and into the pit lane before the line.
func TestRecordedRuns(t *testing.T) {
	g := &fakeGame{installed: true, folder: setupFolder(t)}
	l, _ := newLib(t, g)
	l.Apply()
	feed := func(laps, ms int, fuel float64, pit bool) {
		l.feedTelemetry(g, game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "spa", CompletedLaps: laps, LastLapMs: ms,
			InPit: pit, PitLaneKnown: true, InPitLane: pit, ValidKnown: true, ValidLap: true, Fuel: fuel}, true)
	}
	feed(0, 0, 50, true) // in the garage
	feed(0, 0, 50, false)
	feed(1, 121000, 47, false) // the out-lap
	feed(2, 100000, 44, false)
	feed(2, 100000, 43, true) // back to the garage
	feed(3, 0, 43, true)      // counted without a time
	feed(3, 0, 43, false)
	feed(4, 121000, 40, false) // the out-lap
	feed(4, 121000, 37, true)  // into the pit lane
	feed(5, 116000, 37, true)  // the in-lap ends there
	r, err := l.SessionReport(1)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, lp := range r.Laps {
		got += lp.Pits + " "
	}
	if want := "out none out in "; got != want {
		t.Errorf("laps %q, want %q", got, want)
	}
	if len(r.Stints) != 2 || r.Stints[0].ToLap != 2 || r.Stints[1].FromLap != 3 {
		t.Errorf("stints %+v", r.Stints)
	}
}

// The fuel left at the end of a lap is recorded (Q-LT2) and stored; laps recorded before that have none.
func TestFuelLeft(t *testing.T) {
	g := &fakeGame{installed: true, folder: setupFolder(t)}
	l, _ := newLib(t, g)
	l.Apply()
	feed := func(laps, ms int, fuel float64, pit bool) {
		l.feedTelemetry(g, game.Telemetry{Live: true, Session: "race", Car: "ferrari_296_gt3", Track: "spa", CompletedLaps: laps, LastLapMs: ms,
			InPit: pit, PitLaneKnown: true, InPitLane: pit, ValidKnown: true, ValidLap: true, Fuel: fuel}, true)
	}
	feed(0, 0, 50, false)
	feed(1, 140000, 46.5, false)
	feed(2, 139000, 43.1, false)
	r, err := l.SessionReport(1)
	if err != nil || len(r.Laps) != 2 || r.Laps[0].FuelEnd != 46.5 || r.Laps[1].FuelEnd != 43.1 {
		t.Fatalf("fuel left: %+v %v", r.Laps, err)
	}
	old := &store.Lap{SessionID: 1, LapMs: 138000, Valid: true}
	if err := l.db.InsertLap(old); err != nil {
		t.Fatal(err)
	}
	if r, _ = l.SessionReport(1); len(r.Laps) != 3 || r.Laps[2].FuelEnd != 0 {
		t.Fatalf("a lap without a known fuel level: %+v", r.Laps)
	}
}
