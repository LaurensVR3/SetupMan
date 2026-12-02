package lmu

import (
	"os"
	"testing"
)

// A copy of the real block from the rig (Telemetry/lmu-rig/LMU_Data.bin, git-ignored, saved 2026-12-02 after
// a practice at Spa, kept open by SimHub after LMU closed) must read as the game showed it.
func TestRigBlock(t *testing.T) {
	b, err := os.ReadFile("../../../Telemetry/lmu-rig/LMU_Data.bin")
	if err != nil {
		t.Skip("no rig copy of the block")
	}
	if len(b) < mapSize {
		t.Fatalf("block %d bytes, layout needs %d", len(b), mapSize)
	}
	var c liveClock
	s, r := parseLive(b, &c)
	if !s.OK || s.T.Off || s.Status != 1 {
		t.Fatalf("sample %+v: want the garage of a session", s)
	}
	if r.track != "Circuit de Spa-Francorchamps" || r.model != "McLaren 720S LMGT3 Evo" || r.vehFile != "10_26_GARA16926271" {
		t.Errorf("texts %+v", r)
	}
	if s.T.Session != "practice" || s.T.CompletedLaps != 5 || s.T.Fuel != 84 || s.T.TankSize != 120 || int(s.T.BrakeBias*100) != 5225 {
		t.Errorf("values %+v", s.T)
	}
}
