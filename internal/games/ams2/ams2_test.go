package ams2

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"setupman/internal/games/gamekit"
)

func TestGroup(t *testing.T) {
	// two setups of one car at one track, from shared setups: the same apart from the middle
	a, b := group("tso55nqbbliy22oabbga"), group("tso55nqbbum7xjeabbga")
	if a == "" || a != b {
		t.Fatalf("%q %q", a, b)
	}
	if group("ts_z96g9abdrynsab0ja") == a || group("short") != "" {
		t.Fatal("groups")
	}
}

func TestSetupsFolder(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"76561190000000001/automobilista 2/vehiclesetups_1_5", "76561190000000001/automobilista 2/vehiclesetups_1_6", "notanid/automobilista 2/vehiclesetups_1_9"} {
		os.MkdirAll(filepath.Join(dir, filepath.FromSlash(p)), 0o755)
	}
	if got := setupsFolder(dir); filepath.Base(got) != "vehiclesetups_1_6" {
		t.Fatalf("folder %q", got)
	}
}

func fakeBlock() []byte {
	b := make([]byte, blockSize)
	pu := func(o int, v uint32) { binary.LittleEndian.PutUint32(b[o:], v) }
	pf := func(o int, v float32) { binary.LittleEndian.PutUint32(b[o:], math.Float32bits(v)) }
	pu(oVersion, 14)
	pu(oGameState, gamePlaying)
	pu(oSessionState, 3)
	pu(oViewedIndex, 1)
	copy(b[oCarName:], "Ginetta G55 GT3")
	copy(b[oCarClassName:], "GT3")
	copy(b[oTrackLocation:], "Goiania")
	copy(b[oTrackVariation:], "Outer")
	copy(b[oTransTrackLoc:], "Goiânia")
	copy(b[oTransTrackVar:], "Externo")
	pl := oParticipants + participantSize
	pu(pl+pLapsComplete, 5)
	pf(pl+pLapDistance, 1900)
	pf(pl+pWorldPos, 12.5)
	pf(oTrackLength, 3800)
	pf(oLastLapTime, 81.234)
	pf(oCurrentTime, 20)
	pu(oPitMode, 0)
	pf(oFuelCapacity, 100)
	pf(oFuelLevel, 0.4)
	pf(oAmbientTemp, 24)
	pf(oTrackTemp, 33)
	binary.LittleEndian.PutUint32(b[oTractionSetting:], 4)
	binary.LittleEndian.PutUint32(b[oAntiLockSetting:], 0xffffffff) // -1
	pf(oBrakeBias, 0.57)
	for w := 0; w < 4; w++ {
		pf(oAirPressure+4*w, 27.5)
		pf(oTyreTemp+4*w, 80)
	}
	copy(b[oTyreCompound:], "Slick Soft")
	pf(oSessionDuration, 20)
	pf(oEventTimeLeft, 600)
	pf(oSpeed, 50)
	return b
}

func TestParse(t *testing.T) {
	b := fakeBlock()
	if err := fits(b); err != nil {
		t.Fatal(err)
	}
	s := parse(b)
	tl := s.T
	if s.Status != 2 || !tl.Live || tl.Session != "qualifying" || tl.Car != "ginetta_g55_gt3" || tl.Track != "goiania.outer" {
		t.Fatalf("sample %+v", s)
	}
	if tl.CompletedLaps != 5 || tl.LastLapMs != 81234 || math.Abs(tl.Fuel-40) > 0.01 || tl.TankSize != 100 || tl.TC != 4 || tl.ABS != -1 {
		t.Fatalf("laps %+v", tl)
	}
	if !tl.ProgressKnown || tl.LapProgress != 0.5 || !tl.TimeLeftKnown || tl.TimeLeftMs != 600000 || tl.SessionLaps != 0 {
		t.Fatalf("progress %+v", tl)
	}
	if !tl.PressuresKnown || tl.Pressures[0] != 27.5 || !tl.WetKnown || tl.WetTyres || math.Abs(tl.BrakeBias-57) > 0.01 || !tl.ValidLap {
		t.Fatalf("tyres %+v", tl)
	}
	if trackTitle(b) != "Goiânia – Externo" {
		t.Fatalf("title %q", trackTitle(b))
	}
	binary.LittleEndian.PutUint32(b[oGameState:], gameFrontEnd)
	if s := parse(b); !s.T.Off {
		t.Fatal("front end not off")
	}
	binary.LittleEndian.PutUint32(b[oVersion:], 9)
	if fits(b) == nil {
		t.Fatal("old version accepted")
	}
	if pressurePsi(190) < 27 || pressurePsi(1.9) < 27 {
		t.Fatal("pressure units")
	}
	for _, c := range append(append([]channel{}, recordChannels...), extraChannels...) {
		if v := c.get(fakeBlock()); math.IsNaN(v) {
			t.Fatalf("%s NaN", c.name)
		}
	}
}

func TestLearnFromSave(t *testing.T) {
	dir := t.TempDir()
	gamekit.DataDir = filepath.Join(dir, "data")
	os.MkdirAll(gamekit.DataDir, 0o755)
	defer func() { gamekit.DataDir = "" }()
	setups := filepath.Join(dir, "vehiclesetups_1_6")
	os.MkdirAll(setups, 0o755)
	enc := func(n byte) []byte {
		b := make([]byte, 2640)
		for i := range b {
			b[i] = byte(i*31) ^ n
		}
		return b
	}
	old := filepath.Join(setups, "tso55nqbbliy22oabbga.vts")
	os.WriteFile(old, enc(1), 0o644)
	long := time.Now().Add(-48 * time.Hour)
	os.Chtimes(old, long, long)

	g := New()
	learnedCalls := 0
	g.OnLearned(func() { learnedCalls++ })
	res, err := g.Scan(setups)
	if err != nil || len(res.Cars) != 1 || res.Cars[0].ID != unknownCar || res.Cars[0].Tracks[0].ID != unknownTrack {
		t.Fatalf("before learning %+v %v", res, err)
	}
	// a session with the Ginetta at Goiânia; the game saves a new setup for it
	now := time.Now()
	g.learnNames("ginetta_g55_gt3", carInfo{"Ginetta G55 GT3", "GT3"}, "goiania.outer", "Goiânia – Externo")
	g.mu.Lock()
	g.seen = []seen{{now.Add(-10 * time.Minute), "ginetta_g55_gt3", "goiania.outer"}, {now, "ginetta_g55_gt3", "goiania.outer"}}
	g.mu.Unlock()
	saved := filepath.Join(setups, "tso55nqbbum7xjeabbga.vts")
	os.WriteFile(saved, enc(2), 0o644)
	os.Chtimes(saved, now.Add(-time.Minute), now.Add(-time.Minute))

	res, _ = g.Scan(setups)
	if learnedCalls == 0 || len(res.Cars) != 1 {
		t.Fatalf("learned %d, cars %+v", learnedCalls, res.Cars)
	}
	c := res.Cars[0]
	if c.ID != "ginetta_g55_gt3" || c.Name != "Ginetta G55 GT3" || c.Class != "GT3" || len(c.Tracks) != 1 || c.Tracks[0].Name != "Goiânia – Externo" {
		t.Fatalf("car %+v", c)
	}
	// the older file of the same car and track (same name group) is placed too
	if n := len(c.Tracks[0].Setups); n != 2 {
		t.Fatalf("setups %d", n)
	}
	if g.GameNamedReason() == "" {
		t.Fatal("AMS2 must not be written")
	}
}

// Two files of one name group learned at different cars: the group places no other file (R-107 unchecked).
func TestGroupConflict(t *testing.T) {
	l := learned{Files: map[string]place{"tso55nqbbliy22oabbga": {"a", "x"}, "tso55nqbbum7xjeabbga": {"b", "x"}},
		Groups: map[string]place{}}
	if !l.groupSeen(group("tso55nqbbum7xjeabbga"), place{"b", "x"}) {
		t.Fatal("conflict not seen")
	}
	l.Groups[group("tso55nqbbliy22oabbga")] = groupConflict
	if _, ok := l.placeOf("tso55nqbbzzzzzzabbga"); ok {
		t.Fatal("placed by a conflicting group")
	}
	if p, ok := l.placeOf("tso55nqbbum7xjeabbga"); !ok || p.Car != "b" {
		t.Fatal("file learned itself")
	}
}
