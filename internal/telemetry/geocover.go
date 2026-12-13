package telemetry

import (
	"math"
	"sort"
)

// Coverage is the share of a line (game x, z) that lies within limit metres of the lines of g. FitToGeo
// leaves out the worst fifth of the points; this doesn't, so a track placed without anyone checking it
// must really lie on the map.
func (g GeoTrack) Coverage(f GeoFit, xs, zs []float64, limit float64) float64 {
	ix := newSegIndex(g.Ways)
	n, on := 0, 0
	lx, lz := 0.0, 0.0
	for i := range xs {
		if i > 0 && math.Hypot(xs[i]-lx, zs[i]-lz) < 5 {
			continue
		}
		lx, lz = xs[i], zs[i]
		n++
		e, nn := f.Apply(xs[i], zs[i])
		if _, _, d := ix.nearest(e, nn, limit); d < limit {
			on++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(on) / float64(n)
}

// Farthest is how far the farthest point of a placed lap lies from the lines (up to limit metres).
func (g GeoTrack) Farthest(f GeoFit, xs, zs []float64, limit float64) float64 {
	ix := newSegIndex(g.Ways)
	far := 0.0
	for i := range xs {
		e, n := f.Apply(xs[i], zs[i])
		if _, _, d := ix.nearest(e, n, limit); d > far {
			far = min(d, limit)
		}
	}
	return far
}

// GeoIDs lists the tracks with shipped data.
func GeoIDs() []string {
	var ids []string
	for id := range geoTracks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
