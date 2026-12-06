package lmu

import (
	"encoding/binary"
	"math"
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
	if err := blockFits(b); err != nil {
		t.Errorf("the real block does not pass the layout check: %v", err)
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

// The rig's block was kept open by SimHub after LMU closed: it names a window that is gone, so it is not
// the live data of an LMU that runs now (D-272), until its clock moves. An empty block holds nothing.
func TestRigBlockStale(t *testing.T) {
	b, err := os.ReadFile("../../../Telemetry/lmu-rig/LMU_Data.bin")
	if err != nil {
		t.Skip("no rig copy of the block")
	}
	g := New()
	if g.fresh(b) || g.fresh(b) {
		t.Fatal("left-over block taken as live")
	}
	o := offInfo + scoringInfoT.offset["mCurrentET"]
	binary.LittleEndian.PutUint64(b[o:], math.Float64bits(f64(b, o)+0.2))
	if !g.fresh(b) {
		t.Error("a block whose clock moves is live")
	}
	if New().fresh(make([]byte, mapSize)) {
		t.Error("empty block taken as live")
	}
}

// The recorded channels from the rig's block: the car stood in the garage at Spa with 84 L, just reset there
// (tyre temperatures and pressures are 0 then).
func TestRigBlockChannels(t *testing.T) {
	b, err := os.ReadFile("../../../Telemetry/lmu-rig/LMU_Data.bin")
	if err != nil {
		t.Skip("no rig copy of the block")
	}
	f := frame{tel: b[offTelem+int(b[offPlayerIdx])*telemT.size:], info: b[offInfo:]}
	for i := 0; i < 18; i++ {
		if sc := b[offVehScoring+i*vehScoringT.size:]; sc[vehScoringT.offset["mIsPlayer"]] == 1 {
			f.sc = sc
		}
	}
	if f.sc == nil {
		t.Fatal("no player in the scoring")
	}
	got := map[string]float64{}
	for _, c := range append(recordChannels, extraChannels...) {
		got[c.name] = c.get(&f)
	}
	for name, want := range map[string]float64{"FUEL": 84, "LAP": 5, "_LAPS": 5, "BRAKE_BIAS": 52.25, "PIT_LANE": 1} {
		if math.Abs(got[name]-want) > 0.01 {
			t.Errorf("%s = %v, want %v", name, got[name], want)
		}
	}
	if b := got["BRAKE_TEMP_LF"]; b < 0 || b > 60 { // about 21 °C after the reset: LMU gives Kelvin (D-268)
		t.Errorf("brake temperature %.1f °C", b)
	}
	if got["SPEED"] > 1 || got["POS_X"] == 0 || got["POS_Z"] == 0 || got["TIME"] < 0 {
		t.Errorf("speed %v, position %v %v, lap clock %v", got["SPEED"], got["POS_X"], got["POS_Z"], got["TIME"])
	}
}
