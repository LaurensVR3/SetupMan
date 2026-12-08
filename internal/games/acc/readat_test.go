package acc

import (
	"testing"
	"time"

	"setupman/internal/game"
)

// Every reading says when it was taken: the reading is handed on for up to a second, and lap starts in a video are
// placed by it (rig 2026-12-08, D-305).
func TestReadingKeepsItsTime(t *testing.T) {
	r := newLiveReaderFor(accLayout)
	r.read = func() sample { return sample{ok: true, status: 2, t: game.Telemetry{Live: true, CurrentLapMs: 1234}} }
	before := time.Now()
	r.step(&driveState{})
	after := time.Now()
	got := r.tele.Load().(*game.Telemetry)
	if got == nil || got.ReadAt.Before(before) || got.ReadAt.After(after) || got.CurrentLapMs != 1234 {
		t.Fatalf("reading %+v, want ReadAt between %v and %v", got, before, after)
	}
}
