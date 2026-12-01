package telemetry

// Placing a line on ordinary roads (rally stages, street circuits; spec D-238). There are far more roads than
// race tracks, so a place counts only when nearly the whole driven line lies on roads and no other place does
// about as well.

import (
	"math"
	"runtime"
	"sort"
	"sync"
)

// StageFit is the best place of a line on a road network, and the best one elsewhere.
type StageFit struct {
	Fit      GeoFit
	Coverage float64 // share of the line within 15 m of a road
	Next     float64 // the same for the best place elsewhere (turned or shifted clearly differently)
	// Tight and NextTight: within 5 m. In a town with roads everywhere, 15 m nearly fits elsewhere too.
	Tight, NextTight float64
}

// Sure: the place is right, and no other is nearly as good.
func (s StageFit) Sure() bool {
	return s.Coverage >= 0.85 && s.Coverage-s.Next >= 0.20 ||
		s.Coverage >= 0.95 && s.Tight >= 0.80 && s.Tight-s.NextTight >= 0.25
}

// FitToRoads searches every turn and shift. The line must be long and winding for the answer to mean anything.
// mirrored: the axes are known to be mirrored against the map (the Assetto games' own coordinates).
func FitToRoads(g GeoTrack, xs, zs []float64, mirrored bool) (StageFit, bool) {
	if len(xs) < 50 || len(g.Ways) == 0 {
		return StageFit{}, false
	}
	ix := newSegIndex(g.Ways)
	var px, pz []float64 // about every 10 m, centred
	for i := range xs {
		if n := len(px); n == 0 || math.Hypot(xs[i]-px[n-1], zs[i]-pz[n-1]) >= 10 {
			px, pz = append(px, xs[i]), append(pz, zs[i])
		}
	}
	cx, cz := 0.0, 0.0
	for i := range px {
		cx, cz = cx+px[i], cz+pz[i]
	}
	cx, cz = cx/float64(len(px)), cz/float64(len(pz))
	for i := range px {
		px[i], pz[i] = px[i]-cx, pz[i]-cz
	}
	dg := newDistGrid(ix, 20)
	const cap = 120.0
	sub := max(1, len(px)/150)
	score := func(f GeoFit, stop float64) float64 {
		var s float64
		for i := 0; i < len(px); i += sub {
			e, n := f.Apply(px[i], pz[i])
			if s += math.Min(dg.at(e, n), cap); s > stop {
				return s
			}
		}
		return s
	}
	type cand struct {
		f GeoFit
		s float64
	}
	mirrors := []bool{true}
	if !mirrored {
		mirrors = []bool{true, false}
	}
	var mu sync.Mutex
	var all []cand
	jobs := make(chan GeoFit)
	var wg sync.WaitGroup
	for w := 0; w < max(1, runtime.NumCPU()-2); w++ { // two cores stay free
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				best := cand{s: math.Inf(1)}
				step := 80.0
				for de := dg.e0; de <= dg.e0+dg.cols*dg.cell; de += step {
					for dn := dg.n0; dn <= dg.n0+dg.rows*dg.cell; dn += step {
						f.E, f.N = de, dn
						if s := score(f, best.s); s < best.s {
							best = cand{f, s}
						}
					}
				}
				for st := step / 2; st > 8; st /= 2 {
					c := best.f
					for a := -1.0; a <= 1; a++ {
						for de := -1.0; de <= 1; de++ {
							for dn := -1.0; dn <= 1; dn++ {
								f := c
								f.Angle, f.E, f.N = c.Angle+a*st/8000, c.E+de*st, c.N+dn*st
								if s := score(f, best.s); s < best.s {
									best = cand{f, s}
								}
							}
						}
					}
				}
				mu.Lock()
				all = append(all, best)
				mu.Unlock()
			}
		}()
	}
	for _, m := range mirrors {
		for a := 0.0; a < 360; a += 1.5 {
			jobs <- GeoFit{Mirror: m, Angle: a * math.Pi / 180, Scale: 1}
		}
	}
	close(jobs)
	wg.Wait()
	sort.Slice(all, func(i, j int) bool { return all[i].s < all[j].s })
	var out StageFit
	type done struct {
		f GeoFit
		c float64
		t float64
	}
	var ds []done
	for _, c := range all[:min(30, len(all))] {
		f := refine(ix, px, pz, c.f, true)
		if math.IsInf(f.RMS, 1) {
			continue
		}
		if math.Abs(f.Scale-1) > 0.0015 { // a map grid differs less than 0.1 % from true metres
			if f = refine(ix, px, pz, c.f, false); math.IsInf(f.RMS, 1) {
				continue
			}
		}
		if p := polish(ix, px, pz, f, true); math.Abs(p.Scale-1) <= 0.0015 {
			f = p
		} else {
			f = polish(ix, px, pz, f, false)
		}
		n, tight, near, sum := 0, 0, 0, 0.0
		for i := range px {
			e, nn := f.Apply(px[i], pz[i])
			_, _, d := ix.nearest(e, nn, 25)
			if d <= 15 {
				n++
			}
			if d <= 5 {
				tight++
			}
			if d < 25 {
				near++
				sum += d * d
			}
		}
		f.RMS = math.Sqrt(sum / float64(max(1, near))) // of all points, not only the best
		ds = append(ds, done{f, float64(n) / float64(len(px)), float64(tight) / float64(len(px))})
	}
	if len(ds) == 0 {
		return out, false
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i].c+ds[i].t > ds[j].c+ds[j].t })
	out.Fit, out.Coverage, out.Tight = ds[0].f, ds[0].c, ds[0].t
	for _, d := range ds[1:] {
		turn := math.Abs(math.Remainder(d.f.Angle-out.Fit.Angle, 2*math.Pi))
		if d.f.Mirror != out.Fit.Mirror || turn > 0.05 || math.Hypot(d.f.E-out.Fit.E, d.f.N-out.Fit.N) > 150 {
			out.Next, out.NextTight = max(out.Next, d.c), max(out.NextTight, d.t)
		}
	}
	ce, cn := out.Fit.Apply(cx, cz)
	oe, on := out.Fit.Apply(0, 0)
	out.Fit.E -= ce - oe
	out.Fit.N -= cn - on
	out.Fit.Points = len(px)
	return out, true
}
