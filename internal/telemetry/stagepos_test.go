package telemetry

import (
	"math"
	"testing"
)

// drive makes the extra log of a stage: 10 readings a second at 20 m/s along x, starting 5 km into the course. At 30 s
// the car spins and stands 4 s, is put back 4 m away and turned; at 60 s it stops, drives 100 m back in 10 s and is put
// back where it stopped.
func drive() (*ExtraLog, ExtraLap) {
	x := &ExtraLog{}
	for _, n := range []string{ExtraLapTime, ExtraStageDist, ExtraPosX, ExtraPosZ, "HEADING"} {
		x.Header.Channels = append(x.Header.Channels, ExtraChannel{Name: n})
	}
	x.Data = make([][]float32, 5)
	px, pz, head := 1000.0, 50.0, 0.0
	add := func(t float64) {
		x.T = append(x.T, float32(t))
		for i, v := range []float64{t * 1000, px + 4000, px, pz, head} {
			x.Data[i] = append(x.Data[i], float32(v))
		}
	}
	for k := 0; k < 900; k++ {
		t := float64(k) / 10
		switch {
		case t < 30:
			px += 2
		case t < 34: // stands, turned round
			head = math.Min(2, head+0.3)
		case k == 340:
			head, pz = 0, 54
		case t < 60:
			px += 2
		case t < 62:
			head = math.Min(3, head+0.2)
		case t < 72:
			px -= 1
		case k == 720:
			px, head = px+100, 0
		default:
			px += 2
		}
		add(t)
	}
	return x, ExtraLap{From: 0, To: 900}
}

func TestStageDistanceAndResets(t *testing.T) {
	x, l := drive()
	d := &LapData{DistHz: 50, Dist: make(Floats, 4500)}
	if !stageDistance(d, x, &l) {
		t.Fatal("not seen as a stage")
	}
	for i := 1; i < len(d.Dist); i++ {
		if d.Dist[i] <= d.Dist[i-1] {
			t.Fatalf("the distance doesn't rise at %d: %v %v", i, d.Dist[i-1], d.Dist[i])
		}
	}
	at := func(s float64) float64 { return float64(d.Dist[int(s*50)]) }
	for _, c := range []struct{ t, want float64 }{{0, 0}, {20, 400}, {32, 598}, {50, 916}, {66, 1114}, {71, 1114}, {80, 1274}} {
		if math.Abs(at(c.t)-c.want) > 6 {
			t.Errorf("at %v s: %.1f m, want about %.0f", c.t, at(c.t), c.want)
		}
	}
	if len(d.Resets) != 2 {
		t.Fatalf("%d resets: %+v", len(d.Resets), d.Resets)
	}
	a, b := d.Resets[0], d.Resets[1]
	if math.Abs(a.T-34) > 0.3 || math.Abs(a.Moved-4) > 0.5 || a.Lost < 3.5 || a.Lost > 5 {
		t.Errorf("first: %+v", a)
	}
	if math.Abs(b.T-72) > 0.3 || math.Abs(b.Moved-100) > 3 || b.Lost < 11.5 || b.Lost > 13 || math.Abs(b.Dist-1114) > 6 {
		t.Errorf("second: %+v", b)
	}
	back := GoingBack(x, l)
	if !back[700] || back[500] || back[800] || len(back) < 80 || len(back) > 110 {
		t.Errorf("%d rows going back", len(back))
	}
}

// The clock stops on the finish line while the car rolls on: seen as a reset in both stages of 2026-12-01.
func TestFinishIsNoReset(t *testing.T) {
	x, l := drive()
	n := len(x.T)
	x.T = append(x.T, x.T[n-1]+0.1)
	for k := range x.Data {
		v := x.Data[k][n-1]
		switch k {
		case 0:
			v += 13 // ms: the clock stopped
		case 1, 2:
			v += 2
		}
		x.Data[k] = append(x.Data[k], v)
	}
	l.To++
	d := &LapData{DistHz: 50, Dist: make(Floats, 4500)}
	if stageDistance(d, x, &l); len(d.Resets) != 2 {
		t.Errorf("%+v", d.Resets)
	}
}

func TestCircuitKeepsItsDistance(t *testing.T) {
	x, l := drive()
	x.Header.Channels[1].Name = "SOMETHING"
	d := &LapData{DistHz: 50, Dist: Floats{1, 2, 3}}
	if stageDistance(d, x, &l) || d.Dist[2] != 3 || d.Resets != nil || GoingBack(x, l) != nil {
		t.Error("a circuit was changed")
	}
	if stageDistance(d, nil, nil) || GoingBack(x, ExtraLap{}) != nil {
		t.Error("no extra log")
	}
}

// The game's positions come a little unevenly: at 44 m/s one step of 3.8 m followed by one of 5.2 m is no reset
// (rig 2026-12-08, D-305).
func TestUnevenReadingsAreNoReset(t *testing.T) {
	x, l := drive()
	old := x.Data[2][199]
	for r := 100; r < 200; r++ { // up to 44 m/s from 10 s on, with one short and one long step at 15 s
		step := float32(2 + 2.4*min(1, float64(r-100)/40)) // speeding up at 6 m/s²
		switch r {
		case 150:
			step = 3.8
		case 151:
			step = 5.15
		}
		x.Data[2][r] = x.Data[2][r-1] + step
	}
	moved := x.Data[2][199] - old
	for r := 200; r < len(x.T); r++ { // the rest of the drive moves along
		x.Data[2][r] += moved
	}
	for r := range x.T {
		x.Data[1][r] = x.Data[2][r] + 4000
	}
	s, ok := readStage(x, &l)
	if !ok {
		t.Fatal("not seen as a stage")
	}
	rs := s.resets()
	for _, r := range rs {
		if r.T < 25 {
			t.Errorf("reset at %.1f s: %+v", r.T, r)
		}
	}
	if len(rs) != 2 {
		t.Errorf("%d resets, want the drive's 2: %+v", len(rs), rs)
	}
}
