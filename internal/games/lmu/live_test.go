package lmu

import (
	"encoding/binary"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// block builds a made-up LMU_Data block: the player is car 2 in the telemetry and car 1 in the scoring.
type block []byte

func (b block) f64(o int, v float64) { binary.LittleEndian.PutUint64(b[o:], math.Float64bits(v)) }
func (b block) i32(o int, v int)     { binary.LittleEndian.PutUint32(b[o:], uint32(int32(v))) }
func (b block) i16(o int, v int)     { binary.LittleEndian.PutUint16(b[o:], uint16(int16(v))) }
func (b block) str(o int, s string)  { copy(b[o:], s) }

func makeBlock(et float64) block {
	b := make(block, mapSize)
	b[offHasVehicle], b[offPlayerIdx] = 1, 2
	io := func(n string) int { return offInfo + scoringInfoT.offset[n] }
	b.i32(io("mNumVehicles"), 3)
	b.i32(io("mSession"), 11) // race
	b[io("mInRealtime")] = 1
	b.f64(io("mAmbientTemp"), 24)
	b.f64(io("mTrackTemp"), 33)
	b.f64(io("mLapDist"), 13626)
	b.f64(io("mCurrentET"), 600)
	b.f64(io("mEndET"), 3600)
	b.i32(io("mMaxLaps"), 2147483647) // a timed race
	b.str(io("mTrackName"), "Circuit de la Sarthe")

	sc := offVehScoring + 1*vehScoringT.size
	so := func(n string) int { return sc + vehScoringT.offset[n] }
	b[so("mIsPlayer")] = 1
	b.i16(so("mTotalLaps"), 4)
	b.f64(so("mLastLapTime"), 236.512)
	b.f64(so("mTimeIntoLap"), 61.25)
	b.f64(so("mLapDist"), 3406.5)
	b[so("mCountLapFlag")] = 2
	b.str(so("mVehFilename"), "75_26_PROT92649671.VEH")
	b.str(so("mVehicleName"), "Manthey #91:LM")

	tel := offTelem + 2*telemT.size
	to := func(n string) int { return tel + telemT.offset[n] }
	b.f64(to("mElapsedTime"), et)
	b.f64(to("mLocalVel"), 0)
	b.f64(to("mLocalVel")+16, -55) // 55 m/s forwards
	b.f64(to("mFuel"), 61.5)
	b.f64(to("mFuelCapacity"), 120)
	b.f64(to("mRearBrakeBias"), 0.455)
	b[to("mTC")], b[to("mTCMax")], b[to("mABS")], b[to("mABSMax")] = 4, 11, 6, 11
	b.str(to("mVehicleModel"), "Porsche 911 GT3 R LMGT3")
	b.str(to("mFrontTireCompoundName"), "Medium")
	b.str(to("mRearTireCompoundName"), "Medium")
	for i := 0; i < 4; i++ {
		w := to("mWheels") + i*wheelT.size
		b.f64(w+wheelT.offset["mPressure"], 186)                  // kPa ≈ 27 psi
		b.f64(w+wheelT.offset["mTireCarcassTemperature"], 358.15) // 85 °C
	}
	return b
}

func TestParseLive(t *testing.T) {
	var clock liveClock
	s, _ := parseLive(makeBlock(100), &clock)
	if !s.OK || s.Status != 3 {
		t.Fatalf("first sample: clock not seen moving yet, so paused: %+v", s)
	}
	s, r := parseLive(makeBlock(101), &clock)
	tl := s.T
	if s.Status != 2 || !tl.Live || tl.Session != "race" || s.Speed < 197 || s.Speed > 199 {
		t.Fatalf("driving: %+v", s)
	}
	if tl.CompletedLaps != 4 || tl.LastLapMs != 236512 || tl.CurrentLapMs != 61250 || !tl.ValidLap || tl.InPit {
		t.Errorf("laps %+v", tl)
	}
	if tl.Fuel != 61.5 || tl.TankSize != 120 || tl.AirTemp != 24 || tl.RoadTemp != 33 || tl.TC != 4 || tl.ABS != 6 || tl.Map != -1 {
		t.Errorf("car values %+v", tl)
	}
	if math.Abs(tl.BrakeBias-54.5) > 1e-9 || math.Abs(tl.Pressures[0]-26.98) > 0.01 || math.Abs(tl.TyreTemps[3]-85) > 1e-9 || tl.WetTyres {
		t.Errorf("bias, tyres %+v", tl)
	}
	if tl.TimeLeftMs != 3_000_000 || tl.SessionLaps != 0 || math.Abs(tl.LapProgress-0.25) > 0.001 {
		t.Errorf("session %+v", tl)
	}
	if r.vehFile != "75_26_PROT92649671.VEH" || r.model != "Porsche 911 GT3 R LMGT3" || r.track != "Circuit de la Sarthe" {
		t.Errorf("names %+v", r)
	}
	s, _ = parseLive(makeBlock(101), &clock)
	if s.Status != 3 || s.T.Live {
		t.Errorf("clock stands still: paused, %+v", s)
	}
	menu := makeBlock(102)
	menu[offHasVehicle] = 0
	if s, _ = parseLive(menu, &clock); !s.OK || !s.T.Off {
		t.Errorf("main menu %+v", s)
	}
}

// The live data names the car's .veh file and model; SetupMan's car id is the //VEH folder of the setups.
func TestLiveCar(t *testing.T) {
	raw, err := os.ReadFile("testdata/gt3.svm")
	if err != nil {
		t.Fatal(err)
	}
	g := New()
	fields, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	g.carOf(fields)
	if got := g.carFor(raw2("75_26_EXAMPLE.VEH", "")); got != "911GT3R_2024" {
		t.Errorf("by .veh file: %q", got)
	}
	if got := g.carFor(raw2("other_livery.VEH", "Porsche 911 GT3 R LMGT3")); got != "911GT3R_2024" {
		t.Errorf("by model name: %q", got)
	}
	if got := g.carFor(raw2("x.VEH", "Ferrari 296 LMGT3")); got != "Ferrari 296 LMGT3" {
		t.Errorf("a car without setups keeps the game's name: %q", got)
	}
	if !g.SameCar("Porsche 911 GT3 R LMGT3", "911GT3R_2024") || g.SameCar("Ferrari 296 LMGT3", "911GT3R_2024") {
		t.Error("SameCar")
	}
	for in, want := range map[string]string{"Circuit de la Sarthe": "Le Mans", "Autodromo Nazionale Monza": "Monza", "Lemans": "Le Mans", "Spa": "Spa-Francorchamps"} {
		if got := trackName(in); got != want {
			t.Errorf("track %q: %q", in, got)
		}
	}
}

func raw2(veh, model string) raw { return raw{vehFile: veh, model: model} }

// The laps of the rig test R-82 (lap start times from LMU's results file): LMU timed only lap 2; the
// out-lap, the lap into the pit lane and the cut lap are timed from the lap start times, the lap cut short
// by the return to the garage is not (D-267).
func TestOwnLapTimes(t *testing.T) {
	var c liveClock
	for i, s := range []struct {
		laps     int
		start    float64
		game     float64
		inGarage bool
		want     int
	}{
		{0, 20, -1, false, 0},                // out of the garage
		{1, 168.47, -1, false, 148470},       // the out-lap
		{1, 168.47, -1, false, 148470},       // the same lap, a second later
		{2, 310.717, 142.246, false, 142246}, // LMU's own time
		{3, 463.45, 142.246, false, 152733},  // into the pit lane: LMU's time is still the one of lap 2
		{4, 611.836, -1, false, 148386},      // a cut lap
		{5, 694.178, -1, true, 0},            // reset to the garage
	} {
		if got := c.lapTime(s.laps, s.start, s.game, s.inGarage, s.start); got != s.want {
			t.Errorf("sample %d: lap time %d, want %d", i, got, s.want)
		}
	}
}

// The first lap of a session (rig 2026-12-03, Monza): LMU starts lap 0 at clock 0, the car leaves the garage at
// 93.2 s and crosses the line at 214.6 s. The out-lap is timed from leaving the garage (D-275). A later visit
// to the garage times the next out-lap from leaving it again, not from the lap start before the visit.
func TestOutLapFromGarage(t *testing.T) {
	var c liveClock
	for i, s := range []struct {
		laps     int
		start    float64
		inGarage bool
		now      float64
		want     int
	}{
		{0, 0, true, 90, 0},              // in the garage
		{0, 0, false, 93.2, 0},           // out of the garage
		{0, 0, false, 150, 0},            // the out-lap
		{1, 214.6, false, 214.7, 121400}, // the line: timed from leaving the garage
		{2, 315.4, false, 315.5, 100800}, // a flying lap
		{3, 380, true, 380, 0},           // reset to the garage
		{3, 380, false, 500, 0},          // out again after two minutes
		{4, 620, false, 620.1, 120000},   // timed from leaving the garage
	} {
		if got := c.lapTime(s.laps, s.start, -1, s.inGarage, s.now); got != s.want {
			t.Errorf("sample %d: lap time %d, want %d", i, got, s.want)
		}
	}
}

// LMU running without its shared memory for half a minute: plugins are off (D-272).
func TestLiveHint(t *testing.T) {
	g := New()
	now := time.Now()
	if g.LiveHint() != "" {
		t.Error("no hint before LMU was seen")
	}
	g.lastRead, g.noBlock = now, now.Add(-10*time.Second)
	if g.LiveHint() != "" {
		t.Error("no hint in the first half minute (LMU may still be loading)")
	}
	g.noBlock = now.Add(-40 * time.Second)
	if h := g.LiveHint(); !strings.Contains(h, "Enable Plugins") {
		t.Errorf("hint %q", h)
	}
	g.lastRead = now.Add(-time.Minute)
	if g.LiveHint() != "" {
		t.Error("no hint once LMU has closed")
	}
}
