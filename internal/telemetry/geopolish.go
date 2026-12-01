package telemetry

// The last step of placing a line (D-242). Pairing points with their closest map point lets a line slide along the
// road only very slowly, so that stopped metres away. Here each point only has to lie ON the closest line
// (point-to-line, Gauss-Newton), which converges in a few steps. Points far off count less (Huber).

import (
	"math"
	"sort"
)

// nearestDir is nearest, with the direction of the line found (ok false: nothing within limit).
func (ix *segIndex) nearestDir(e, n, limit float64) (pe, pn, ue, un float64, ok bool) {
	k := ix.key(e, n)
	best := limit * limit
	r := int32(math.Ceil(limit / ix.cell))
	for a := k[0] - r; a <= k[0]+r; a++ {
		for b := k[1] - r; b <= k[1]+r; b++ {
			for _, i := range ix.grid[[2]int32{a, b}] {
				s := ix.seg[i]
				dx, dy := s[2]-s[0], s[3]-s[1]
				l := dx*dx + dy*dy
				if l == 0 {
					continue
				}
				t := math.Max(0, math.Min(1, ((e-s[0])*dx+(n-s[1])*dy)/l))
				qe, qn := s[0]+t*dx, s[1]+t*dy
				if dd := (qe-e)*(qe-e) + (qn-n)*(qn-n); dd < best {
					best, pe, pn, ok = dd, qe, qn, true
					l = math.Sqrt(l)
					ue, un = dx/l, dy/l
				}
			}
		}
	}
	return
}

// polish improves a placement that is already close. The RMS is of every point within 25 m of a line.
func polish(ix *segIndex, px, pz []float64, f GeoFit, freeScale bool) GeoFit {
	limit := 25.0
	type res struct{ r, je, jn, ja, jk float64 }
	measure := func(f GeoFit) ([]res, float64) {
		var rs []res
		sum := 0.0
		c, s := math.Cos(f.Angle), math.Sin(f.Angle)
		for i := range px {
			x, z := px[i], pz[i]
			if f.Mirror {
				z = -z
			}
			re, rn := c*x-s*z, s*x+c*z
			e, n := f.Scale*re+f.E, f.Scale*rn+f.N
			qe, qn, ue, un, ok := ix.nearestDir(e, n, limit)
			if !ok {
				continue
			}
			ne, nn := -un, ue
			rs = append(rs, res{(e-qe)*ne + (n-qn)*nn, ne, nn, f.Scale * (-rn*ne + re*nn), re*ne + rn*nn})
			sum += (e-qe)*(e-qe) + (n-qn)*(n-qn)
		}
		if len(rs) == 0 {
			return nil, math.Inf(1)
		}
		return rs, math.Sqrt(sum / float64(len(rs)))
	}
	p := 3
	if freeScale {
		p = 4
	}
	for it := 0; it < 60; it++ {
		rs, _ := measure(f)
		if len(rs) < 30 {
			break
		}
		abs := make([]float64, len(rs))
		for i, r := range rs {
			abs[i] = math.Abs(r.r)
		}
		sort.Float64s(abs)
		h := math.Max(0.2, 1.5*abs[len(abs)/2])
		var m [4][5]float64
		for _, r := range rs {
			w := 1.0
			if a := math.Abs(r.r); a > h {
				w = h / a
			}
			j := [4]float64{r.je, r.jn, r.ja, r.jk}
			for a := 0; a < p; a++ {
				for b := 0; b < p; b++ {
					m[a][b] += w * j[a] * j[b]
				}
				m[a][4] -= w * j[a] * r.r
			}
		}
		d, ok := solve(m, p)
		if !ok {
			break
		}
		f.E, f.N, f.Angle = f.E+d[0], f.N+d[1], f.Angle+d[2]
		if freeScale {
			f.Scale += d[3]
		}
		if math.Abs(d[0])+math.Abs(d[1]) < 0.001 && math.Abs(d[2]) < 1e-7 && math.Abs(d[3]) < 1e-7 {
			break
		}
	}
	_, f.RMS = measure(f)
	return f
}

// solve: Gaussian elimination of p equations; the right-hand sides are in column 4.
func solve(m [4][5]float64, p int) (d [4]float64, ok bool) {
	for i := 0; i < p; i++ {
		k := i
		for r := i + 1; r < p; r++ {
			if math.Abs(m[r][i]) > math.Abs(m[k][i]) {
				k = r
			}
		}
		m[i], m[k] = m[k], m[i]
		if math.Abs(m[i][i]) < 1e-9 {
			return d, false
		}
		for r := 0; r < p; r++ {
			if r != i {
				q := m[r][i] / m[i][i]
				for c := 0; c < 5; c++ {
					m[r][c] -= q * m[i][c]
				}
			}
		}
	}
	for i := 0; i < p; i++ {
		d[i] = m[i][4] / m[i][i]
	}
	return d, true
}
