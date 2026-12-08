package telemetry

// Rally stages (D-244): laps are lined up by the position along the stage the game reports, not by the metres driven.
// After a spin, driving back or a reset to the track the metres driven no longer say where the car is. Resets are
// found in the car's positions.

import "math"

// ExtraStageDist is the position along the stage, m (AC Rally).
const ExtraStageDist = "STAGE_DIST"

// StageReset is one reset to the track.
type StageReset struct {
	T      float64 `json:"t"`      // seconds on the stage clock
	Dist   float64 `json:"dist"`   // where, on the lap's distance
	Moved  float64 `json:"moved"`  // metres the car was moved
	Turned float64 `json:"turned"` // degrees
	Lost   float64 `json:"lost"`   // seconds until the car passed the furthest point it had reached
}

// minStep keeps the distance rising while the car stands still or drives back, so every moment has its own place.
const minStep = 0.002

// stageLap are the rows of a stage with a usable clock and position.
type stageLap struct{ t, real, pos, x, z, head []float64 } // real: seconds that really passed; the clock stops at the finish

func readStage(x *ExtraLog, l *ExtraLap) (s stageLap, ok bool) {
	if x == nil || l == nil {
		return s, false
	}
	ti, di, xi, zi, hi := x.Index(ExtraLapTime), x.Index(ExtraStageDist), x.Index(ExtraPosX), x.Index(ExtraPosZ), x.Index("HEADING")
	if ti < 0 || di < 0 || xi < 0 || zi < 0 {
		return s, false
	}
	for r := l.From; r < l.To; r++ {
		t := float64(x.Data[ti][r]) / 1000
		if n := len(s.t); n > 0 && t <= s.t[n-1] || x.Data[xi][r] == 0 && x.Data[zi][r] == 0 {
			continue // a pause, or no data yet
		}
		h := 0.0
		if hi >= 0 {
			h = float64(x.Data[hi][r])
		}
		s.real = append(s.real, float64(x.T[r]))
		s.t, s.pos = append(s.t, t), append(s.pos, float64(x.Data[di][r]))
		s.x, s.z, s.head = append(s.x, float64(x.Data[xi][r])), append(s.z, float64(x.Data[zi][r])), append(s.head, h)
	}
	if n := len(s.t); n < 50 || s.pos[n-1]-s.pos[0] < 200 {
		return s, false
	}
	for i := len(s.pos) - 1; i >= 0; i-- {
		s.pos[i] -= s.pos[0] // a variant can start anywhere along the course
	}
	return s, true
}

// at is the furthest position reached at time t.
func (s stageLap) at(t float64, from *int, best *float64) float64 {
	for *from+1 < len(s.t) && s.t[*from+1] <= t {
		*from++
		*best = max(*best, s.pos[*from])
	}
	p := s.pos[*from]
	if i := *from; i+1 < len(s.t) && t > s.t[i] {
		p += (s.pos[i+1] - p) * (t - s.t[i]) / (s.t[i+1] - s.t[i])
	}
	return max(*best, p)
}

// stageDistance replaces a lap's distance by the position along the stage. False: not a stage.
func stageDistance(d *LapData, x *ExtraLog, l *ExtraLap) bool {
	s, ok := readStage(x, l)
	if !ok || len(d.Dist) < 2 {
		return false
	}
	from, best := 0, 0.0
	prev := 0.0
	for i := range d.Dist {
		v := s.at(d.DistT0+float64(i)/float64(d.DistHz), &from, &best)
		if i > 0 {
			v = max(v, prev+minStep)
		}
		d.Dist[i], prev = float32(v), v
	}
	dist := func(t float64) float64 {
		i := int(math.Round((t - d.DistT0) * float64(d.DistHz)))
		return float64(d.Dist[min(max(i, 0), len(d.Dist)-1)])
	}
	for _, r := range s.resets() {
		r.Dist = dist(r.T)
		d.Resets = append(d.Resets, r)
	}
	return true
}

// resets: the car is suddenly elsewhere (more than full grip could do) or turned round between two readings.
func (s stageLap) resets() (out []StageReset) {
	far := 0.0
	for i := range s.t {
		if i >= 2 {
			dt := s.real[i] - s.real[i-1]
			d := math.Hypot(s.x[i]-s.x[i-1], s.z[i]-s.z[i-1])
			turn := math.Abs(math.Remainder(s.head[i]-s.head[i-1], 2*math.Pi)) * 180 / math.Pi
			// the speed before: the fastest of the last three steps, as the game's positions come a little
			// unevenly (one step 3.8 m, the next 5.2 m at the same speed, rig 2026-12-08, D-305)
			v := -1.0
			for k := i - 1; k >= max(1, i-3); k-- {
				if dp := s.real[k] - s.real[k-1]; dp > 0 {
					v = max(v, math.Hypot(s.x[k]-s.x[k-1], s.z[k]-s.z[k-1])/dp)
				}
			}
			jump := dt < 2 && v >= 0 && d > v*dt+12.5*dt*dt+1
			if jump || turn > 60 && d < 0.5 {
				if n := len(out); n > 0 && s.t[i]-out[n-1].T < 2 { // the move, then the turn: one reset
					out[n-1].Moved = max(out[n-1].Moved, d)
					out[n-1].Turned = max(out[n-1].Turned, turn)
				} else {
					out = append(out, StageReset{T: s.t[i], Moved: d, Turned: turn, Lost: s.lost(i, far)})
				}
			}
		}
		far = max(far, s.pos[i])
	}
	return out
}

// lost is the time between first reaching the furthest point before row i and passing it again.
func (s stageLap) lost(i int, far float64) float64 {
	a, b := 0, i
	for a < i && s.pos[a] < far-3 { // a car that turns round creeps a little further
		a++
	}
	for b < len(s.t)-1 && s.pos[b] <= far+0.5 {
		b++
	}
	return s.t[b] - s.t[a]
}

// GoingBack tells which rows of a stage lie behind the furthest point reached by more than 5 m: driving back, and
// after a reset. They are left out of the line that is drawn. Nil: not a stage.
func GoingBack(x *ExtraLog, l ExtraLap) map[int]bool {
	if _, ok := readStage(x, &l); !ok {
		return nil
	}
	di := x.Index(ExtraStageDist)
	out := map[int]bool{}
	far := math.Inf(-1)
	for r := l.From; r < l.To; r++ {
		p := float64(x.Data[di][r])
		if p < far-5 {
			out[r] = true
		}
		far = max(far, p)
	}
	return out
}
