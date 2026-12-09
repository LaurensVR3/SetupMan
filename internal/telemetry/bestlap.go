package telemetry

// Realistic best lap (spec D-314): the fastest lap that can be pieced together from the user's own
// laps, joining two laps only where the car was in the same state on both (calm stretch, same
// speed, gear and pedals, and where the car position is known the same place across the track,
// heading the same way). The rule comes from learning racing controllers (Rosolia & Borrelli,
// Learning MPC): a lap may switch to an earlier lap only at a state that lap really had, because
// what that lap did from there is known to be drivable. The sum of the best sectors, which data
// loggers show, ignores this and joins laps nobody could drive.
//
// The laps are put on one track coordinate (metres along the fastest lap that has car positions),
// checked every few metres, and the fastest legal route over the join points is found exactly.

import (
	"math"
	"sort"
)

// BestHz is how many samples per second the laps are handed in at.
const BestHz = 20

// Tolerances (Q-OL4: tuned by Claude on the owner's laps, no setting for the user).
const (
	bestStep     = 5.0                 // metres between the points where laps may be joined
	joinSpeed    = 1.5                 // km/h
	joinThrottle = 15.0                // % of pedal travel
	joinBrake    = 10.0                // % of pedal travel
	joinLatG     = 0.4                 // G: more cornering than this is no place to join
	joinLat      = 0.6                 // metres across the track
	joinHeading  = 1.5 * math.Pi / 180 // radians, against the track
	joinCost     = 0.01                // seconds per join: a join must win more than the noise of the readings
	joinGuess    = 4.0                 // metres a join without car position may be off: it costs the time to drive them (with alignNear: on the owner's laps with position, hidden, never faster than the truth)
	minPiece     = 100.0               // metres a piece is driven at least before the next join
	posSmooth    = 20                  // samples (1 s) either side: positions correct the speed distance slowly
	latSmooth    = 3                   // samples either side for the place across the track
	projectLimit = 30.0                // metres: a car farther from the reference line is not on it (position not used)
	alignShift   = 40.0                // metres a lap without position may be moved to line up with the reference
	alignStep    = 50.0                // metres between the places a lap without position is lined up by its turning
	alignWindow  = 80.0                // metres either side compared there
	alignClear   = 5.0                 // metres: a match must be clearly better than any move this far away
	alignNear    = 30.0                // metres from a well-matched place where a lap without position may be joined
	alignTurn    = 0.002               // radians per metre of variation needed (a 500 m radius): straights are skipped
)

// BestIn is one lap, every value sampled at i/BestHz seconds from the lap start.
type BestIn struct {
	LapS     float64
	Dist     []float64 // metres driven (speed integrated)
	Speed    []float64 // km/h
	Gear     []float64 // nil when not known
	Throttle []float64 // %, nil when not known
	Brake    []float64 // %, nil when not known
	LatG     []float64 // G, nil when not known
	Curv     []float64 // how sharply the car turns, radians per metre (yaw rate ÷ speed), nil when not known
	X, Z     []float64 // car position (horizontal), NaN where not known; nil without
}

// BestPiece is one stretch of the realistic best lap, driven by one of the laps.
type BestPiece struct {
	Index   int     `json:"-"`    // the lap that drives it: index into the laps handed in
	From    float64 `json:"from"` // metres along the track
	To      float64 `json:"to"`
	T0      float64 `json:"t0"` // that lap's own time at From and To, seconds
	T1      float64 `json:"t1"`
	Certain bool    `json:"certain"` // the join at From was checked with the car position on both laps (first piece: true)
}

// BestResult is the realistic best lap.
type BestResult struct {
	Length  float64     // metres of the track coordinate
	Time    float64     // seconds
	Pieces  []BestPiece // in lap order
	Sum     float64     // sum of the best sectors, seconds (not drivable)
	Ref     int         // the lap the track coordinate comes from
	S       [][]float64 // per lap: metres along the track at i/BestHz
	Exact   []bool      // per lap: put on the track by its car position (else lined up by its turning or speed)
	Anchors [][]float64 // per lap without position: where on the track it was matched well (metres)
}

// lapGrid is one lap at the join points.
type lapGrid struct {
	t, speed, gear, thr, brk, latg, lat, head []float64
	exact                                     bool
	anchored                                  []bool // without position: near a well-matched place (nil: everywhere)
}

// BestLap works out the realistic best lap of laps (at least one). sectors are where the sectors
// for the sum of best sectors begin, as shares of the lap (nil: ten equal sectors).
func BestLap(laps []BestIn, sectors []float64) *BestResult {
	if len(laps) == 0 {
		return nil
	}
	S, lat, anchors, L, ref, exact := trackPositions(laps)
	n := int(math.Round(L / bestStep))
	if n < 10 {
		return nil
	}
	step := L / float64(n)
	grids := make([]lapGrid, len(laps))
	for a := range laps {
		grids[a] = gridOf(laps[a], S[a], lat[a], exact[a], n, step)
		if !exact[a] { // joins without position only near a place where this lap was matched well
			grids[a].anchored = make([]bool, n+1)
			for _, s := range anchors[a] {
				for k := max(0, int((s-alignNear)/step)); k <= min(n, int((s+alignNear)/step)+1); k++ {
					if math.Abs(float64(k)*step-s) <= alignNear {
						grids[a].anchored[k] = true
					}
				}
			}
		}
	}
	res := &BestResult{Length: L, Ref: ref, S: S, Exact: exact, Anchors: anchors}
	res.Time, res.Pieces = bestRoute(grids, n, step)
	res.Sum = sectorSum(grids, n, sectors)
	return res
}

// ---------- the track coordinate ----------

// trackPositions puts every lap on one coordinate: metres along the reference lap (the fastest
// with car positions, else the fastest). Laps with positions are projected onto the reference
// line (lat = metres across it); the others are lined up by their speed trace.
func trackPositions(laps []BestIn) (S, lat, anchors [][]float64, L float64, ref int, exact []bool) {
	S, lat, anchors, exact = make([][]float64, len(laps)), make([][]float64, len(laps)), make([][]float64, len(laps)), make([]bool, len(laps))
	ref = -1
	for a := range laps {
		if hasPositions(laps[a]) && (ref < 0 || laps[a].LapS < laps[ref].LapS) {
			ref = a
		}
	}
	var line *refLine
	if ref >= 0 {
		line = newRefLine(laps[ref])
		if line == nil {
			ref = -1
		}
	}
	if ref < 0 {
		for a := range laps {
			if ref < 0 || laps[a].LapS < laps[ref].LapS {
				ref = a
			}
		}
	}
	r := laps[ref]
	if line != nil {
		L = line.length
		if s, la, ok := line.project(r); ok {
			S[ref], lat[ref], exact[ref] = s, la, true
		}
	}
	if S[ref] == nil { // no positions: the reference's own distance is the coordinate
		S[ref] = append([]float64(nil), r.Dist...)
		L = endDist(r)
	}
	for a := range laps {
		if a == ref {
			continue
		}
		if line != nil && hasPositions(laps[a]) {
			if s, la, ok := line.project(laps[a]); ok {
				S[a], lat[a], exact[a] = s, la, true
				continue
			}
		}
		S[a], anchors[a] = alignLap(laps[a], r, S[ref], L)
	}
	return
}

// endDist is the distance a lap covered up to its end (the last sample lies just before it).
func endDist(l BestIn) float64 {
	n := len(l.Dist)
	if n == 0 {
		return 0
	}
	rest := l.LapS - float64(n-1)/BestHz
	return l.Dist[n-1] + math.Max(0, rest)*l.Speed[n-1]/3.6
}

func hasPositions(l BestIn) bool {
	if len(l.X) != len(l.Dist) || len(l.Z) != len(l.Dist) || len(l.Dist) < 50 {
		return false
	}
	known := 0
	for i := range l.X {
		if !math.IsNaN(l.X[i]) && !math.IsNaN(l.Z[i]) {
			known++
		}
	}
	return known >= len(l.X)*9/10
}

// refLine is the reference lap's line: points at least a metre apart with their distance along it.
type refLine struct {
	x, z, s []float64
	length  float64
}

func newRefLine(l BestIn) *refLine {
	r := &refLine{}
	for i := range l.X {
		x, z := l.X[i], l.Z[i]
		if math.IsNaN(x) || math.IsNaN(z) {
			continue
		}
		if k := len(r.x); k > 0 {
			d := math.Hypot(x-r.x[k-1], z-r.z[k-1])
			if d < 1 {
				continue
			}
			r.s = append(r.s, r.s[k-1]+d)
		} else {
			r.s = append(r.s, 0)
		}
		r.x, r.z = append(r.x, x), append(r.z, z)
	}
	k := len(r.x)
	if k < 50 {
		return nil
	}
	// the lap ends where it began: close the line
	r.length = r.s[k-1] + math.Hypot(r.x[0]-r.x[k-1], r.z[0]-r.z[k-1])
	return r
}

// nearest finds the point of the line nearest (x, z) on the segments lo … hi (wrapping round).
func (r *refLine) nearest(x, z float64, lo, hi int) (s, side, d float64, at int) {
	k := len(r.x)
	d = math.Inf(1)
	for j := lo; j <= hi; j++ {
		i := ((j % k) + k) % k
		i2 := (i + 1) % k
		ax, az := r.x[i], r.z[i]
		bx, bz := r.x[i2], r.z[i2]
		dx, dz := bx-ax, bz-az
		seg := dx*dx + dz*dz
		f := 0.0
		if seg > 0 {
			f = math.Max(0, math.Min(1, ((x-ax)*dx+(z-az)*dz)/seg))
		}
		px, pz := ax+f*dx, az+f*dz
		if dd := math.Hypot(x-px, z-pz); dd < d {
			segLen := math.Sqrt(seg)
			end := r.length
			if i2 != 0 {
				end = r.s[i2]
			}
			d, at = dd, i
			s = r.s[i] + f*(end-r.s[i])
			side = 0
			if segLen > 0 {
				side = ((x-ax)*dz - (z-az)*dx) / segLen // left or right of the line
			}
		}
	}
	return
}

// project puts a lap with car positions on the line: metres along it and across it, per sample.
// ok is false when the lap is too often far from the line (another layout, a bad log).
func (r *refLine) project(l BestIn) (S, lat []float64, ok bool) {
	n := len(l.Dist)
	S, lat = make([]float64, n), make([]float64, n)
	known := make([]bool, n)
	k := len(r.x)
	at, found, far, have := 0, false, 0, 0
	for i := 0; i < n; i++ {
		x, z := l.X[i], l.Z[i]
		if math.IsNaN(x) || math.IsNaN(z) {
			continue
		}
		var s, side, d float64
		if !found {
			s, side, d, at = r.nearest(x, z, 0, k-1)
		} else {
			s, side, d, at = r.nearest(x, z, at-20, at+200)
			if d > projectLimit {
				s, side, d, at = r.nearest(x, z, 0, k-1)
			}
		}
		found = true
		if d > projectLimit {
			far++
			continue
		}
		// the first readings may lie just before the line (end of the reference), the last just past it
		if i < n/4 && s > r.length*0.75 {
			s -= r.length
		} else if i > n*3/4 && s < r.length*0.25 {
			s += r.length
		}
		S[i], lat[i], known[i] = s, side, true
		have++
	}
	if have < n*8/10 || far > n/10 {
		return nil, nil, false
	}
	fillByDistance(S, known, l.Dist)
	// The game's positions jump a little from reading to reading; the distance from the speed is
	// smooth but drifts. Take the distance from the speed and correct it slowly by the positions
	// (over about two seconds), so the time at a place is not decided by one noisy reading.
	corr := make([]float64, n)
	for i := range corr {
		corr[i] = S[i] - l.Dist[i]
	}
	corr = smooth(corr, posSmooth)
	for i := range S {
		S[i] = l.Dist[i] + corr[i]
	}
	lat = smoothNaN(lat, known, latSmooth)
	for i := 1; i < n; i++ { // a car never goes back along the track
		S[i] = math.Max(S[i], S[i-1])
	}
	for i := range lat {
		if !known[i] {
			lat[i] = math.NaN()
		}
	}
	return S, lat, true
}

// fillByDistance fills unknown values from the nearest known ones, moved by the distance driven.
func fillByDistance(S []float64, known []bool, dist []float64) {
	last := -1
	for i := range S {
		if !known[i] {
			continue
		}
		if last < 0 {
			for j := 0; j < i; j++ {
				S[j] = S[i] - (dist[i] - dist[j])
			}
		} else if i-last > 1 {
			span := dist[i] - dist[last]
			for j := last + 1; j < i; j++ {
				f := 0.5
				if span > 0 {
					f = (dist[j] - dist[last]) / span
				}
				S[j] = S[last] + f*(S[i]-S[last])
			}
		}
		last = i
	}
	if last >= 0 {
		for j := last + 1; j < len(S); j++ {
			S[j] = S[last] + (dist[j] - dist[last])
		}
	}
}

// alignLap lines a lap without car position up with the reference. With the yaw rate it follows
// how sharply the car turns per metre, which is the shape of the track more than the driver's
// choice: every alignStep metres the lap is moved to where its turning matches the reference best
// (measured on the owner's laps with car position: much closer than by speed, where a later
// braking point looks like a move along the track). Without it, around every braking zone by the
// speed trace. In between it is stretched evenly. Returns metres along the track per sample.
func alignLap(l, r BestIn, refS []float64, L float64) (S, matched []float64) {
	lt, rt := endDist(l), endDist(r)
	if lt <= 0 || rt <= 0 {
		return append([]float64(nil), l.Dist...), nil
	}
	k := rt / lt
	var anchors [][2]float64 // (lap distance stretched to the reference's length, reference distance)
	if len(l.Curv) == len(l.Dist) && len(r.Curv) == len(r.Dist) {
		anchors = turningAnchors(l, r, k, rt)
	} else {
		anchors = speedAnchors(l, r, k, rt)
	}
	matched = []float64{0, L} // every lap starts and ends on the line
	for _, a := range anchors {
		matched = append(matched, interpBy(r.Dist, refS, a[1]))
	}
	anchors = append([][2]float64{{0, 0}}, anchors...)
	anchors = append(anchors, [2]float64{rt, rt})
	from, to := []float64{}, []float64{}
	for _, a := range anchors {
		if n := len(from); n == 0 || a[0] > from[n-1]+1 && a[1] > to[n-1]+1 { // only going forward
			from, to = append(from, a[0]), append(to, a[1])
		}
	}
	out := make([]float64, len(l.Dist))
	for i, d := range l.Dist {
		rd := interpBy(from, to, d*k)              // the reference's distance
		out[i] = interpBy(r.Dist, refS, rd)        // its place on the track
		if rd >= r.Dist[len(r.Dist)-1] && rt > 0 { // past the reference's last sample
			out[i] = refS[len(refS)-1] + (rd-r.Dist[len(r.Dist)-1])*(L-refS[len(refS)-1])/math.Max(1e-9, rt-r.Dist[len(r.Dist)-1])
		}
		if i > 0 {
			out[i] = math.Max(out[i], out[i-1])
		}
	}
	return out, matched
}

// bestShift finds the move (metres, lo … hi, to 0.1 m) with the smallest error; ok is false when
// the best lies at the edge of the range (no clear match).
func bestShift(lo, hi float64, errAt func(shift float64) (float64, bool)) (float64, bool) {
	best, bestErr := 0.0, math.Inf(1)
	try := func(s float64) {
		if e, ok := errAt(s); ok && e < bestErr {
			best, bestErr = s, e
		}
	}
	for s := lo; s <= hi; s++ {
		try(s)
	}
	if math.IsInf(bestErr, 1) || best <= lo || best >= hi {
		return 0, false
	}
	c := best
	for s := c - 1; s <= c+1; s += 0.1 {
		try(s)
	}
	return best, true
}

// turningAnchors: in every turn of the reference (where its turning per metre varies enough), the
// move that matches the lap's turning best, searched on its own (not from the move before, so
// errors don't add up) and kept only when it clearly beats every move more than alignClear metres
// away.
func turningAnchors(l, r BestIn, k, rt float64) [][2]float64 {
	lc, rc := smooth(l.Curv, 2), smooth(r.Curv, 2) // the yaw rate is noisy (kerbs)
	lapCurv := func(d float64) float64 { return interpBy(l.Dist, lc, d/k) }
	var out [][2]float64
	for c := alignStep; c < rt-alignStep; c += alignStep {
		lo, hi := c-alignWindow, c+alignWindow
		var idx []int
		mean, sq := 0.0, 0.0
		for j, d := range r.Dist {
			if d >= lo && d <= hi {
				idx = append(idx, j)
				mean += rc[j]
				sq += rc[j] * rc[j]
			}
		}
		if len(idx) < 10 {
			continue
		}
		mean /= float64(len(idx))
		if sq/float64(len(idx))-mean*mean < alignTurn*alignTurn { // no turn here: nothing to match
			continue
		}
		errAt := func(s float64) (float64, bool) {
			e := 0.0
			for _, j := range idx {
				if d := r.Dist[j] + s; d < 0 || d > rt {
					return 0, false
				}
				diff := rc[j] - lapCurv(r.Dist[j]+s)
				e += diff * diff
			}
			return e / float64(len(idx)), true
		}
		s, ok := bestShift(-alignShift, alignShift, errAt)
		if !ok {
			continue
		}
		best, _ := errAt(s)
		clear := true
		for o := -alignShift; o <= alignShift; o++ {
			if math.Abs(o-s) < alignClear {
				continue
			}
			if e, ok := errAt(o); ok && e < best*2 {
				clear = false
				break
			}
		}
		if clear {
			out = append(out, [2]float64{c + s, c})
		}
	}
	return out
}

// speedAnchors: around every braking zone of the reference, the move that matches the shape of the
// lap's speed trace best (not its level: a lap can be faster all through a turn).
func speedAnchors(l, r BestIn, k, rt float64) [][2]float64 {
	lapSpeed := func(d float64) float64 { return interpBy(l.Dist, l.Speed, d/k) }
	var out [][2]float64
	for _, apex := range speedMinima(r.Dist, r.Speed) {
		lo, hi := apex-200, apex+30
		s, ok := bestShift(-alignShift, alignShift, func(shift float64) (float64, bool) {
			var diffs []float64
			mean := 0.0
			for j, d := range r.Dist {
				if d < lo || d > hi || d+shift < 0 || d+shift > rt {
					continue
				}
				diff := r.Speed[j] - lapSpeed(d+shift)
				diffs = append(diffs, diff)
				mean += diff
			}
			if len(diffs) <= 20 {
				return 0, false
			}
			mean /= float64(len(diffs))
			e := 0.0
			for _, d := range diffs {
				e += (d - mean) * (d - mean)
			}
			return e / float64(len(diffs)), true
		})
		if ok {
			out = append(out, [2]float64{apex + s, apex})
		}
	}
	return out
}

// speedMinima returns where the speed has a minimum that it drops into and rises out of by at
// least 15 km/h (the slow point of a turn), in metres.
func speedMinima(dist, speed []float64) []float64 {
	const h = 15
	var out []float64
	if len(speed) < 10 {
		return out
	}
	falling, maxV, minV, minAt := false, speed[0], 0.0, 0.0
	for i, v := range speed {
		if !falling {
			maxV = math.Max(maxV, v)
			if v < maxV-h {
				falling, minV, minAt = true, v, dist[i]
			}
			continue
		}
		if v < minV {
			minV, minAt = v, dist[i]
		}
		if v > minV+h {
			out = append(out, minAt)
			falling, maxV = false, v
		}
	}
	return out
}

// interpBy reads ys at x, xs going up (clamped at the ends).
func interpBy(xs, ys []float64, x float64) float64 {
	n := len(xs)
	if n == 0 {
		return 0
	}
	if x <= xs[0] {
		return ys[0]
	}
	if x >= xs[n-1] {
		return ys[n-1]
	}
	i := sort.SearchFloat64s(xs, x)
	if i <= 0 {
		return ys[0]
	}
	span := xs[i] - xs[i-1]
	if span <= 0 {
		return ys[i]
	}
	return ys[i-1] + (ys[i]-ys[i-1])*(x-xs[i-1])/span
}

// ---------- the laps at the join points ----------

func gridOf(l BestIn, S, lat []float64, exact bool, n int, step float64) lapGrid {
	g := lapGrid{exact: exact}
	g.t = make([]float64, n+1)
	m := len(S)
	for k := 0; k <= n; k++ {
		s := float64(k) * step
		var t float64
		switch {
		case k == 0:
			t = 0
		case k == n:
			t = l.LapS
		case m == 0 || s <= S[0]:
			t = 0
		case s >= S[m-1]:
			t = float64(m-1) / BestHz
		default:
			i := sort.SearchFloat64s(S, s) // first sample at or past s
			span := S[i] - S[i-1]
			f := 1.0
			if span > 0 {
				f = (s - S[i-1]) / span
			}
			t = (float64(i-1) + f) / BestHz
		}
		g.t[k] = math.Min(math.Max(t, 0), l.LapS)
		if k > 0 && g.t[k] < g.t[k-1] {
			g.t[k] = g.t[k-1]
		}
	}
	at := func(v []float64, round bool) []float64 {
		if v == nil {
			return nil
		}
		out := make([]float64, n+1)
		for k, t := range g.t {
			f := t * BestHz
			i := int(f)
			switch {
			case i >= len(v)-1:
				out[k] = v[len(v)-1]
			case round:
				out[k] = v[int(math.Round(f))]
			default:
				out[k] = v[i] + (v[i+1]-v[i])*(f-float64(i))
			}
		}
		return out
	}
	g.speed, g.gear, g.thr, g.brk, g.latg = at(l.Speed, false), at(l.Gear, true), at(l.Throttle, false), at(l.Brake, false), at(l.LatG, false)
	if exact {
		g.lat = at(lat, false)
		// heading against the track: how fast the car moves across it per metre along it
		g.head = make([]float64, n+1)
		for k := range g.head {
			a, b := max(k-2, 0), min(k+2, n)
			g.head[k] = math.Atan((g.lat[b] - g.lat[a]) / (float64(b-a) * step))
		}
	}
	return g
}

// calm: no hard cornering at point k (braking is allowed: it is matched by the pedal).
func (g *lapGrid) calm(k int) bool {
	return g.latg == nil || math.Abs(g.latg[k]) <= joinLatG
}

// joinable says whether a lap may switch from a to b at point k, and whether the car position
// confirmed it.
func joinable(a, b *lapGrid, k int) (ok, certain bool) { return joinableAt(a, k, b, k) }

// joinableAt compares a at point ka with b at point kb (the line: the end of one lap with the
// start of another).
func joinableAt(a *lapGrid, ka int, b *lapGrid, kb int) (ok, certain bool) {
	if !a.calm(ka) || !b.calm(kb) || math.Abs(a.speed[ka]-b.speed[kb]) > joinSpeed {
		return false, false
	}
	if a.gear != nil && b.gear != nil && a.gear[ka] != b.gear[kb] {
		return false, false
	}
	if a.thr != nil && b.thr != nil && math.Abs(a.thr[ka]-b.thr[kb]) > joinThrottle {
		return false, false
	}
	if a.brk != nil && b.brk != nil && math.Abs(a.brk[ka]-b.brk[kb]) > joinBrake {
		return false, false
	}
	if a.anchored != nil && !a.anchored[ka] || b.anchored != nil && !b.anchored[kb] {
		return false, false
	}
	if a.exact && b.exact {
		if math.IsNaN(a.lat[ka]) || math.IsNaN(b.lat[kb]) || math.Abs(a.lat[ka]-b.lat[kb]) > joinLat ||
			math.Abs(a.head[ka]-b.head[kb]) > joinHeading {
			return false, false
		}
		return true, true
	}
	return true, false
}

// routeCheck, in tests, gets the best route's cost as found and as read back from its pieces.
var routeCheck func(found, readBack float64)

// pair is two laps that may be joined at a point (a to b).
type pair struct {
	a, b    int32
	certain bool
}

// bestRoute finds the fastest way round. A lap is a loop: whatever lap finishes it must cross the
// line the way the lap it started with did (else the start would profit from a better last turn
// than the one driven), so every lap is tried as the start.
func bestRoute(grids []lapGrid, n int, step float64) (float64, []BestPiece) {
	m := len(grids)
	pairs := make([][]pair, n+1) // the joins possible at every point, worked out once
	for k := 1; k < n; k++ {
		for a := 0; a < m; a++ {
			for b := 0; b < m; b++ {
				if a == b {
					continue
				}
				if ok, certain := joinable(&grids[a], &grids[b], k); ok {
					pairs[k] = append(pairs[k], pair{int32(a), int32(b), certain})
				}
			}
		}
	}
	bestT, bestP := math.Inf(1), []BestPiece(nil)
	for start := 0; start < m; start++ {
		if t, p := routeFrom(grids, pairs, n, step, start); p != nil && t < bestT {
			bestT, bestP = t, p
		}
	}
	return bestT, bestP
}

// routeFrom finds the fastest way round starting with lap start: on each stretch between two points
// one lap drives; at a point the lap may change to another it is joinable with, once the piece it
// leaves is at least minPiece long (exact shortest route; the state is the lap driving and how long
// its piece is). nil when no lap can finish it.
func routeFrom(grids []lapGrid, pairs [][]pair, n int, step float64, start int) (float64, []BestPiece) {
	m := len(grids)
	M := max(1, int(math.Ceil(minPiece/step))) // stretches a piece needs before the next join
	W := M + 1                                 // piece lengths 0 … M (M = long enough)
	inf := math.Inf(1)
	cost, next := make([]float64, m*W), make([]float64, m*W)
	for i := range cost {
		cost[i] = inf
	}
	cost[start*W] = 0
	joinFrom := make([][]int32, n+1) // at point k: the lap a piece of length 0 was joined from
	fromM := make([][]bool, n+1)     // at point k: a long-enough piece was already long enough before
	for k := 0; k < n; k++ {
		if len(pairs[k]) > 0 {
			joinFrom[k] = make([]int32, m)
			for b := range joinFrom[k] {
				joinFrom[k][b] = -1
			}
			for _, pr := range pairs[k] {
				a, b := int(pr.a), int(pr.b)
				c := cost[a*W+M] + joinCost
				if !pr.certain { // the laps may be a few metres apart here: only worth it when it wins more
					c += joinGuess / math.Max(grids[a].speed[k]/3.6, 10)
				}
				if c < cost[b*W] {
					cost[b*W], joinFrom[k][b] = c, int32(a)
				}
			}
		}
		for i := range next {
			next[i] = inf
		}
		fromM[k+1] = make([]bool, m)
		for b := 0; b < m; b++ {
			dt := grids[b].t[k+1] - grids[b].t[k]
			for c := 0; c < W; c++ {
				v := cost[b*W+c]
				if v == inf {
					continue
				}
				nc := min(c+1, M)
				if v+dt < next[b*W+nc] {
					next[b*W+nc] = v + dt
					if nc == M {
						fromM[k+1][b] = c == M
					}
				}
			}
		}
		cost, next = next, cost
	}
	endB, endC := -1, 0
	for b := 0; b < m; b++ {
		if b != start {
			if ok, _ := joinableAt(&grids[b], n, &grids[start], 0); !ok {
				continue
			}
		}
		for c := 0; c < W; c++ {
			if cost[b*W+c] < inf && (endB < 0 || cost[b*W+c] < cost[endB*W+endC]) {
				endB, endC = b, c
			}
		}
	}
	if endB < 0 {
		return inf, nil
	}
	dpCost := cost[endB*W+endC]
	// back from the line: driver[k] = the lap that drives the stretch k … k+1
	driver := make([]int, n)
	b, c := endB, endC
	for k := n; k > 0; k-- {
		driver[k-1] = b
		switch {
		case c < M:
			c--
		case !fromM[k][b]:
			c = M - 1
		}
		if c == 0 && k-1 > 0 {
			b, c = int(joinFrom[k-1][b]), M
		}
	}
	var pieces []BestPiece
	total := 0.0
	for k := 0; k < n; {
		a := driver[k]
		j := k
		for j < n && driver[j] == a {
			j++
		}
		p := BestPiece{Index: a, From: float64(k) * step, To: float64(j) * step, T0: grids[a].t[k], T1: grids[a].t[j], Certain: true}
		if k > 0 {
			_, p.Certain = joinable(&grids[driver[k-1]], &grids[a], k)
		}
		total += p.T1 - p.T0
		pieces = append(pieces, p)
		k = j
	}
	if routeCheck != nil {
		paid := 0.0 // what the joins cost on top of the time
		for i := 1; i < len(pieces); i++ {
			paid += joinCost
			if !pieces[i].Certain {
				k := int(math.Round(pieces[i].From / step))
				paid += joinGuess / math.Max(grids[pieces[i-1].Index].speed[k]/3.6, 10)
			}
		}
		routeCheck(dpCost, total+paid)
	}
	return total, pieces
}

// smooth averages each value with w values on either side.
func smooth(v []float64, w int) []float64 {
	out := make([]float64, len(v))
	sum, cnt := 0.0, 0
	lo, hi := 0, 0 // window [lo, hi)
	for i := range v {
		for hi < len(v) && hi <= i+w {
			sum += v[hi]
			cnt++
			hi++
		}
		for lo < i-w {
			sum -= v[lo]
			cnt--
			lo++
		}
		out[i] = sum / float64(cnt)
	}
	return out
}

// smoothNaN averages the known values with w values on either side (unknown values stay as they are).
func smoothNaN(v []float64, known []bool, w int) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		if !known[i] {
			out[i] = v[i]
			continue
		}
		sum, cnt := 0.0, 0
		for j := max(0, i-w); j <= min(len(v)-1, i+w); j++ {
			if known[j] {
				sum += v[j]
				cnt++
			}
		}
		out[i] = sum / float64(cnt)
	}
	return out
}

// sectorSum adds up every sector's fastest time over all laps.
func sectorSum(grids []lapGrid, n int, sectors []float64) float64 {
	var bounds []int
	if len(sectors) == 0 {
		for i := 0; i < 10; i++ {
			bounds = append(bounds, n*i/10)
		}
	} else {
		bounds = append(bounds, 0)
		for _, s := range sectors {
			k := int(math.Round(s * float64(n)))
			if k > bounds[len(bounds)-1] && k < n {
				bounds = append(bounds, k)
			}
		}
	}
	bounds = append(bounds, n)
	sum := 0.0
	for i := 0; i+1 < len(bounds); i++ {
		best := math.Inf(1)
		for a := range grids {
			best = math.Min(best, grids[a].t[bounds[i+1]]-grids[a].t[bounds[i]])
		}
		sum += best
	}
	return sum
}
