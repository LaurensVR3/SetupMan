package r3e

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/compare"
	"setupman/internal/setup"
)

// a few entries in the form of RaceRoom's r3e-data.json
const catalogSample = `{"cars":{
 "6057":{"Name":"Audi R8 LMS","BrandName":"Audi","Id":6057,"Class":1703},
 "8604":{"Name":"Audi R8 LMS GT3 EVO","BrandName":"Audi","Id":8604,"Class":1703},
 "252":{"Name":"Aquila CR1 Sports GT","BrandName":"Aquila","Id":252,"Class":255}},
 "classes":{"1703":{"Name":"GTR 3","Id":1703},"255":{"Name":"Aquila CR1 Cup","Id":255}},
 "tracks":{"3869":{"Name":"Circuit de Spa-Francorchamps - 2015","Id":3869,"layouts":[{"Name":"Grand Prix","Track":3869,"Id":3870}]}}}`

func testCatalog(t *testing.T) *catalog {
	c, err := parseCatalog([]byte(catalogSample))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSlugAndCar(t *testing.T) {
	if s := slug("Audi R8 LMS (2017) – Evo"); s != "audi_r8_lms_2017_evo" {
		t.Fatalf("slug %q", s)
	}
	c := testCatalog(t)
	for file, want := range map[string][2]string{
		"audi_r8_lms_gt3_evo_race_26c": {"audi_r8_lms_gt3_evo", "race_26c"}, // the longest car name wins
		"audi_r8_lms_quali":            {"audi_r8_lms", "quali"},
		"something_else":               {"", "something_else"},
	} {
		car, name := c.carOfFile(file)
		if car != want[0] || name != want[1] {
			t.Errorf("%s: %q %q", file, car, name)
		}
	}
}

func TestGameNameFor(t *testing.T) {
	g := New()
	if n := g.GameNameFor("audi_r8_lms", "ABC Race 26C"); n != "audi_r8_lms_abc_race_26c" {
		t.Fatalf("name %q", n)
	}
	if n := g.GameNameFor("audi_r8_lms", "audi_r8_lms_race"); n != "audi_r8_lms_race" {
		t.Fatalf("name kept %q", n)
	}
}

func TestScan(t *testing.T) {
	dir := t.TempDir()
	g := New()
	g.cat.cat, g.cat.check = testCatalog(t), time.Now() // no install on the test machine
	put := func(rel string, b []byte) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, b, 0o644)
	}
	enc := func(n byte) []byte {
		b := []byte{0x0f, 0xb1, 0xff, 0xff, 4, 0, 0, 0}
		for i := 0; i < 64; i++ {
			b = append(b, byte(i*37)^n)
		}
		return b
	}
	put("Circuit de Spa-Francorchamps - 2015/Grand Prix/audi_r8_lms_race.svm", enc(1))
	put("Circuit de Spa-Francorchamps - 2015/Grand Prix/audi_r8_lms_quali.svm", enc(2))
	put("Circuit de Spa-Francorchamps - 2015/Grand Prix/mystery_car_x.svm", enc(3))
	put("Circuit de Spa-Francorchamps - 2015/stray.svm", enc(4))
	res, err := g.Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	cars := map[string]int{}
	for _, c := range res.Cars {
		for _, tr := range c.Tracks {
			cars[c.ID+"@"+tr.ID] = len(tr.Setups)
			if c.ID == "audi_r8_lms" && (c.Class != "GTR 3" || tr.Folder != "Circuit de Spa-Francorchamps - 2015/Grand Prix") {
				t.Errorf("car %+v track %+v", c, tr)
			}
			if c.ID == "audi_r8_lms" && len(tr.Pairs) == 1 && (tr.Pairs[0].Identical || !tr.Pairs[0].Unreadable) {
				t.Errorf("two different encrypted files compared as %+v", tr.Pairs[0])
			}
		}
	}
	tid := "circuit_de_spa_francorchamps_2015.grand_prix"
	if cars["audi_r8_lms@"+tid] != 2 || cars[unknownCar+"@"+tid] != 1 || len(res.Ignored) != 1 {
		t.Fatalf("cars %v ignored %v", cars, res.Ignored)
	}
	if n := g.TrackName(tid); n != "Circuit de Spa-Francorchamps - 2015 – Grand Prix" {
		t.Fatalf("track %q", n)
	}
	if f := g.TrackFolder(tid); f != "Circuit de Spa-Francorchamps - 2015/Grand Prix" {
		t.Fatalf("folder %q", f)
	}
}

func TestParseSetup(t *testing.T) {
	g := New()
	a, _ := g.ParseSetup([]byte("0123456789abcdefXXXX"))
	b, _ := g.ParseSetup([]byte("0123456789abcdefYYYY"))
	if len(a) != 1 || a[0].Path != setup.ContentPath || compare.Fingerprint(a) == compare.Fingerprint(b) {
		t.Fatalf("fields %+v", a)
	}
	txt, _ := g.ParseSetup([]byte("[GENERAL]\nFrontWing=5\nRearWing=7\nBrakeBias=0.56 // front\n"))
	if len(txt) != 3 || txt[2].Num != 0.56 {
		t.Fatalf("text %+v", txt)
	}
	if _, err := g.ParseSetup([]byte("x")); err == nil {
		t.Fatal("tiny file accepted")
	}
}

// fakeBlock makes a block of the size SetupMan reads, with the header's own description filled in.
func fakeBlock() []byte {
	b := make([]byte, readSize)
	put := func(name string, v int32) { binary.LittleEndian.PutUint32(b[s(name):], uint32(v)) }
	putF := func(o int, v float32) { binary.LittleEndian.PutUint32(b[o:], math.Float32bits(v)) }
	put("version_major", 3)
	put("version_minor", 6)
	put("all_drivers_offset", int32(s("num_cars")))
	put("driver_data_size", int32(driverDataT.Size))
	put("session_type", 0)
	put("completed_laps", 4)
	put("current_lap_valid", 1)
	put("in_pitlane", 0)
	put("pit_state", 0)
	put("traction_control_setting", 3)
	put("abs_setting", -1)
	put("engine_map_setting", 2)
	put("number_of_laps", -1)
	binary.LittleEndian.PutUint32(b[vi("model_id"):], 8604)
	copy(b[s("track_name"):], "Circuit de Spa-Francorchamps - 2015")
	copy(b[s("layout_name"):], "Grand Prix")
	putF(s("lap_time_previous_self"), 138.456)
	putF(s("lap_time_current_self"), 12.5)
	putF(s("fuel_left"), 55.5)
	putF(s("fuel_capacity"), 120)
	putF(s("brake_bias"), 0.44)
	putF(s("session_time_remaining"), -1)
	putF(s("lap_distance_fraction"), 0.1)
	putF(s("car_speed"), 50)
	for w := 0; w < 4; w++ {
		putF(s("tire_pressure")+4*w, 186)
		o := s("tire_temp") + w*tireTempT.Size
		putF(o, 80)
		putF(o+4, 85)
		putF(o+8, 90)
	}
	binary.LittleEndian.PutUint64(b[p("game_simulation_time"):], math.Float64bits(100))
	return b
}

func TestParseLive(t *testing.T) {
	g := New()
	g.cat.cat, g.cat.check = testCatalog(t), time.Now()
	b := fakeBlock()
	if err := fits(b); err != nil {
		t.Fatal(err)
	}
	st := &liveState{simTime: 99}
	smp := g.parse(b, st)
	tl := smp.T
	if smp.Status != 2 || !tl.Live || tl.Session != "practice" || tl.Car != "audi_r8_lms_gt3_evo" || tl.Track != "circuit_de_spa_francorchamps_2015.grand_prix" {
		t.Fatalf("sample %+v", smp)
	}
	if tl.CompletedLaps != 4 || tl.LastLapMs != 138456 || !tl.ValidLap || tl.Fuel != 55.5 || tl.TankSize != 120 || tl.TC != 3 || tl.ABS != -1 || tl.Map != 2 {
		t.Fatalf("laps %+v", tl)
	}
	if !tl.PressuresKnown || math.Abs(tl.Pressures[0]-26.98) > 0.05 || !tl.TyreTempsKnown || math.Abs(tl.TyreTemps[3]-85) > 0.01 {
		t.Fatalf("tyres %+v", tl)
	}
	if !tl.BiasKnown || math.Abs(tl.BrakeBias-56) > 0.01 || tl.TimeLeftKnown || smp.Speed != 180 {
		t.Fatalf("bias/time %+v", tl)
	}
	// the clock stands still: paused
	if smp := g.parse(b, st); smp.Status != 3 || smp.T.Live {
		t.Fatalf("pause %+v", smp)
	}
	// another layout: refused
	binary.LittleEndian.PutUint32(b[s("driver_data_size"):], 300)
	if fits(b) == nil {
		t.Fatal("wrong driver size accepted")
	}
	// recording channels read the same block
	for _, c := range recordChannels {
		if v := c.get(fakeBlock()); math.IsNaN(v) {
			t.Fatalf("%s NaN", c.name)
		}
	}
}
