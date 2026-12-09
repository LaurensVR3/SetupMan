package telemetry

import (
	"math"
	"testing"
)

// synthLap drives a circle of radius 300 m (1885 m) with speed v(s) km/h and lateral offset lat(s)
// metres; latG(s) is the cornering the lap reports. withPos adds the car position.
func synthLap(v, lat, latG func(s float64) float64, withPos bool) BestIn {
	const R = 300.0
	L := 2 * math.Pi * R
	var l BestIn
	s, dist, t := 0.0, 0.0, 0.0
	dt := 1.0 / BestHz
	for s < L {
		sp := v(s)
		l.Dist = append(l.Dist, dist)
		l.Speed = append(l.Speed, sp)
		l.Gear = append(l.Gear, 3)
		l.Throttle = append(l.Throttle, 100)
		l.Brake = append(l.Brake, 0)
		l.LatG = append(l.LatG, latG(s))
		if withPos {
			th, r := s/R, R+lat(s)
			l.X, l.Z = append(l.X, r*math.Cos(th)), append(l.Z, r*math.Sin(th))
		}
		step := sp / 3.6 * dt
		if s+step >= L {
			t += (L - s) / (sp / 3.6)
			break
		}
		s += step
		dist += step
		t += dt
	}
	l.LapS = t
	return l
}

func flat(v float64) func(float64) float64 { return func(float64) float64 { return v } }

// two laps, each faster in one half, the same on the straight between: the best lap takes the
// first half of one and the second half of the other
func TestBestLapJoinsMatchingLaps(t *testing.T) {
	calm := func(s float64) float64 {
		if s > 800 && s < 1100 || s < 60 || s > 2*math.Pi*300-60 { // the straight, and over the line
			return 0
		}
		return 1.2
	}
	a := synthLap(func(s float64) float64 {
		if s < 800 {
			return 160
		}
		return 140
	}, flat(0), calm, true)
	b := synthLap(func(s float64) float64 {
		if s < 800 {
			return 140
		}
		if s < 1100 {
			return 140 // the same on the straight
		}
		return 160
	}, flat(0), calm, true)
	// a is 160 up to 800, 140 after; b mirrors from 1100: on the straight both drive 140 and match
	res := BestLap([]BestIn{a, b}, nil)
	if res == nil {
		t.Fatal("no result")
	}
	if len(res.Pieces) != 2 || res.Pieces[0].Index != 0 || res.Pieces[1].Index != 1 {
		t.Fatalf("pieces %+v", res.Pieces)
	}
	if !res.Pieces[1].Certain {
		t.Error("join with positions on both laps should be certain")
	}
	if j := res.Pieces[1].From; j < 800 || j > 1100 {
		t.Errorf("join at %.0f m, want on the straight", j)
	}
	// expected: 800 m at 160 + 1085 m at 140 … no: 800 at 160, straight at 140, rest at 160
	L := 2 * math.Pi * 300
	want := 800/(160/3.6) + 300/(140/3.6) + (L-1100)/(160/3.6)
	if math.Abs(res.Time-want) > 0.15 {
		t.Errorf("time %.3f, want about %.3f (a %.3f, b %.3f)", res.Time, want, a.LapS, b.LapS)
	}
	if res.Time >= math.Min(a.LapS, b.LapS) {
		t.Error("the best lap should beat both laps")
	}
	if res.Sum > res.Time+0.01 {
		t.Errorf("sum of best sectors %.3f should not be slower than the realistic best %.3f", res.Sum, res.Time)
	}
}

// the same, but b is 3 km/h slower all along the straight and on another line: never joinable,
// so the best lap is the faster real lap
func TestBestLapRefusesDifferentStates(t *testing.T) {
	calm := func(s float64) float64 { // calm only where the speeds are steady (real speeds don't jump)
		if s > 820 && s < 1080 || s < 60 || s > 2*math.Pi*300-60 {
			return 0
		}
		return 1.2
	}
	a := synthLap(func(s float64) float64 {
		if s < 800 {
			return 160
		}
		return 140
	}, flat(0), calm, true)
	for _, c := range []struct {
		name  string
		speed float64
		lat   float64
	}{{"speed", 137, 0}, {"line", 140, 2}} {
		b := synthLap(func(s float64) float64 {
			if s < 800 {
				return 140
			}
			if s < 1100 {
				return c.speed
			}
			return 160
		}, func(s float64) float64 {
			if s > 700 && s < 1200 {
				return c.lat
			}
			return 0
		}, calm, true)
		res := BestLap([]BestIn{a, b}, nil)
		if len(res.Pieces) != 1 {
			t.Errorf("%s: joined although the laps differ: %+v", c.name, res.Pieces)
			continue
		}
		if best := math.Min(a.LapS, b.LapS); math.Abs(res.Time-best) > 0.05 {
			t.Errorf("%s: time %.3f, want the faster lap %.3f", c.name, res.Time, best)
		}
	}
}

// a lap without car position is lined up by speed; its join is marked less accurate (Q-OL2)
func TestBestLapWithoutPosition(t *testing.T) {
	// turns: slow points the speed alignment can use
	turnSpeed := func(base float64, fast bool, s float64) float64 {
		v := base
		for _, apex := range []float64{300, 760, 1500} {
			if d := math.Abs(s - apex); d < 120 {
				v -= 50 * (1 - d/120)
			}
		}
		if fast && s < 700 {
			v += 15
		}
		return v
	}
	calm := func(s float64) float64 {
		if s > 775 && s < 1100 || s < 60 || s > 2*math.Pi*300-60 { // the straight, and over the line
			return 0
		}
		return 1.2
	}
	a := synthLap(func(s float64) float64 { return turnSpeed(150, true, s) }, flat(0), calm, true)
	b := synthLap(func(s float64) float64 {
		v := turnSpeed(150, false, s)
		if s > 1100 {
			v += 15
		}
		return v
	}, flat(0), calm, false)
	res := BestLap([]BestIn{a, b}, nil)
	if !res.Exact[0] || res.Exact[1] {
		t.Fatalf("exact %v", res.Exact)
	}
	if len(res.Pieces) != 2 || res.Pieces[1].Certain {
		t.Fatalf("want two pieces, the join less accurate: %+v", res.Pieces)
	}
	if res.Time >= math.Min(a.LapS, b.LapS) {
		t.Errorf("time %.3f should beat %.3f and %.3f", res.Time, a.LapS, b.LapS)
	}
	// the speed alignment puts b's turn where a has it
	k := len(res.S[1]) / 2
	if d := math.Abs(res.S[1][k] - b.Dist[k]); d > 3 {
		t.Errorf("b moved %.1f m against its own distance (same track)", d)
	}
}

// a lap is a loop: a lap that crossed the line fast (a better last turn the lap before) may not be
// finished by a lap that crosses it slower, or the start would profit from a turn nobody drove
func TestBestLapClosesTheLoop(t *testing.T) {
	L := 2 * math.Pi * 300
	calm := func(s float64) float64 {
		if s > 800 && s < 1100 || s < 60 || s > L-60 {
			return 0
		}
		return 1.2
	}
	a := synthLap(func(s float64) float64 {
		if s < 400 {
			return 170 // over the line fast
		}
		return 150
	}, flat(0), calm, true)
	b := synthLap(func(s float64) float64 {
		if s > 1100 {
			return 160 // faster after the straight, but over the line at 160, not 170
		}
		return 150
	}, flat(0), calm, true)
	res := BestLap([]BestIn{a, b}, nil)
	if len(res.Pieces) != 1 {
		t.Fatalf("a's fast start was finished by b: %+v", res.Pieces)
	}
	// with b's end as fast as a's start, the join is fine
	c := synthLap(func(s float64) float64 {
		if s > 1100 {
			return 170
		}
		return 150
	}, flat(0), calm, true)
	res = BestLap([]BestIn{a, c}, nil)
	if len(res.Pieces) != 2 || res.Pieces[0].Index != 0 || res.Pieces[1].Index != 1 {
		t.Fatalf("want a then c: %+v", res.Pieces)
	}
}

// the route read back from the search costs what the search found (random laps)
func TestBestLapRouteReadBack(t *testing.T) {
	bad := 0
	routeCheck = func(found, back float64) {
		if math.Abs(found-back) > 1e-6 {
			bad++
			if bad < 4 {
				t.Errorf("found %.6f, read back %.6f", found, back)
			}
		}
	}
	defer func() { routeCheck = nil }()
	rnd := uint64(1)
	next := func() float64 {
		rnd = rnd*6364136223846793005 + 1442695040888963407
		return float64(rnd>>11) / (1 << 53)
	}
	for trial := 0; trial < 5; trial++ {
		var laps []BestIn
		for i := 0; i < 6; i++ {
			bumps := [4]float64{next() * 6, next() * 6, next() * 6, next() * 6}
			withPos := next() > 0.3
			laps = append(laps, synthLap(func(s float64) float64 {
				return 150 + bumps[int(s/500)%4] + 2*math.Sin(s/37)
			}, func(s float64) float64 { return 0.3 * math.Sin(s/53) }, func(s float64) float64 {
				if int(s/150)%3 == 0 {
					return 0
				}
				return 1
			}, withPos))
		}
		if r := BestLap(laps, nil); r != nil {
			t.Logf("trial %d: %d pieces", trial, len(r.Pieces))
		}
	}
}
