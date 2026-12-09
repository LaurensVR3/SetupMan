package ace

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestParseLive(t *testing.T) {
	ph, gr, st := make([]byte, physicsSize), make([]byte, graphicsSize), make([]byte, staticSize)
	pi := func(b []byte, o, v int) { binary.LittleEndian.PutUint32(b[o:], uint32(int32(v))) }
	pf := func(b []byte, o int, v float64) {
		binary.LittleEndian.PutUint32(b[o:], math.Float32bits(float32(v)))
	}
	same := func(s string) string { return s }
	if s := parseLive(ph, gr, st, same, same); !s.OK || s.T.Live || !s.T.Off || s.T.Car != "" || s.T.PressuresKnown || s.T.TempsKnown || s.T.TankKnown {
		t.Errorf("empty pages: %+v", s)
	}
	pi(gr, gStatus, 2)
	pi(gr, gLaps, 3)
	pi(gr, gLastMs, 98765)
	pi(gr, gCurrentMs, 12000)
	pf(gr, gFuel, 31.5)
	pf(gr, gNpos, 0.25)
	pi(gr, gLocation, 4)
	pi(gr, gTimeLeft, 600000)
	gr[gValid] = 1
	gr[gElectronics+eTC], gr[gElectronics+eABS], gr[gElectronics+eMap] = 5, 2, 1
	pf(gr, gMaxFuel, 110)
	copy(gr[gCarModel:], "ks_ferrari_296_gt3\x00junk")
	copy(st[sTrack:], "Road Atlanta")
	copy(st[sConfig:], "GP")
	copy(st[sName:], "Practice")
	pf(ph, pSpeed, 180)
	pf(ph, pAir, 26)
	pf(ph, pRoad, 34)
	for i := 0; i < 4; i++ {
		pf(ph, pPress+4*i, 26.5)
		pf(ph, pCore+4*i, 85)
	}
	car := func(s string) string { return pick(s, []string{"KTM X Bow GT2", "Ferrari 296 GT3"}) }
	s := parseLive(ph, gr, st, car, same)
	l := s.T
	if !s.OK || !l.Live || l.Off || l.Car != "Ferrari 296 GT3" || l.Track != "Road Atlanta" || l.Session != "practice" || l.CompletedLaps != 3 || l.LastLapMs != 98765 ||
		l.CurrentLapMs != 12000 || l.Fuel != 31.5 || !l.ValidLap || l.InPitLane || !l.PitLaneKnown || l.TC != 5 || l.ABS != 2 || l.Map != 1 || !l.PressuresKnown || !l.TyreTempsKnown ||
		l.TankSize != 110 || l.LapProgress != 0.25 || l.TimeLeftMs != 600000 || l.AirTemp != 26 || s.Speed != 180 {
		t.Errorf("%+v", s)
	}
	pi(gr, gLocation, 3) // pit exit
	gr[gPitBox] = 1
	if s := parseLive(ph, gr, st, car, same); !s.T.InPitLane || !s.InPit || !s.T.InPit {
		t.Errorf("pit lane: %+v", s)
	}
	copy(st[sName:], "Free Roam"+string([]byte{0, 0, 0}))
	pi(gr, gTimeLeft, -29036)
	if s := parseLive(ph, gr, st, car, same); s.T.TimeLeftKnown {
		t.Errorf("free roam: %+v", s.T)
	}
	pi(gr, gStatus, 77)
	if s := parseLive(ph, gr, st, car, same); s.OK {
		t.Error("another layout was read as this one")
	}
	if s := parseLive(ph[:100], gr, st, car, same); s.OK {
		t.Error("a short page was read")
	}
	for _, c := range []struct {
		kind        int
		name, phase string
		want        string
	}{{0, "", "", "time attack"}, {1, "", "", "race"}, {0, "Qualifying 1", "", "qualifying"}, {3, "", "Practice", "practice"}, {-1, "", "", ""}} {
		if got := session(c.kind, c.name, c.phase); got != c.want {
			t.Errorf("session %v: %q", c, got)
		}
	}
	if g := New(); g.SessionTrack("road atlantagp") != "road atlanta" || g.SessionTrack("monza") != "monza" {
		t.Error("telemetry track to session track")
	}
}

// Pages changed by a game update are noticed while driving (D-279).
func TestPagesFit(t *testing.T) {
	gr, st := make([]byte, graphicsSize), make([]byte, staticSize)
	binary.LittleEndian.PutUint32(gr[gStatus:], 2)
	copy(gr[gCarModel:], "ks_ferrari_296_gt3")
	copy(st[sTrack:], "Road Atlanta")
	binary.LittleEndian.PutUint32(gr[gNpos:], math.Float32bits(0.4))
	if err := pagesFit(gr, st); err != nil {
		t.Fatalf("matching pages refused: %v", err)
	}
	moved := append([]byte(nil), gr...)
	copy(moved[gCarModel:], "\x03\x9a\x10junk")
	if pagesFit(moved, st) == nil {
		t.Error("unreadable car name accepted")
	}
	moved = append([]byte(nil), gr...)
	binary.LittleEndian.PutUint32(moved[gNpos:], math.Float32bits(1234))
	if pagesFit(moved, st) == nil {
		t.Error("place on the lap 1234 accepted")
	}
	g := New()
	g.layoutBroken("test")
	if g.LiveHint() == "" {
		t.Error("no notice")
	}
	menu := make([]byte, graphicsSize)
	if pagesFit(menu, nil) != nil {
		t.Error("menu refused")
	}
}
