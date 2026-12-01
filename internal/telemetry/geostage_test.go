package telemetry

import (
	"math"
	"math/rand"
	"testing"
)

// winding is a made-up forest road: 6 km, always turning a little.
func winding(seed int64, x, y float64) (w []float32) {
	r := rand.New(rand.NewSource(seed))
	a, da := r.Float64()*6, 0.0
	for i := 0; i < 300; i++ {
		da = da*0.8 + (r.Float64()-0.5)*0.16
		a += da
		x, y = x+20*math.Cos(a), y+20*math.Sin(a)
		w = append(w, float32(x), float32(y))
	}
	return
}

func TestFitToRoads(t *testing.T) {
	var g GeoTrack
	r := rand.New(rand.NewSource(9))
	for i := int64(0); i < 60; i++ {
		g.Ways = append(g.Ways, winding(100+i, (r.Float64()-0.5)*10000, (r.Float64()-0.5)*10000))
	}
	road := g.Ways[17]
	truth := GeoFit{Mirror: true, Angle: 1.6, Scale: 1, E: 2500, N: -900}
	// the game's coordinates of that road: the placement turned around, with some driving beside the middle
	var xs, zs []float64
	c, s := math.Cos(truth.Angle), math.Sin(truth.Angle)
	for i := 0; i+1 < len(road); i += 2 {
		e, n := float64(road[i])-truth.E+r.NormFloat64()*1.5, float64(road[i+1])-truth.N+r.NormFloat64()*1.5
		xs, zs = append(xs, c*e+s*n), append(zs, -(-s*e+c*n))
	}
	got, ok := FitToRoads(g, xs, zs, true)
	if !ok || got.Coverage < 0.97 || got.Coverage-got.Next < 0.2 {
		t.Fatalf("%+v %v", got, ok)
	}
	for i := range xs {
		e, n := got.Fit.Apply(xs[i], zs[i])
		if d := math.Hypot(e-float64(road[2*i]), n-float64(road[2*i+1])); d > 12 {
			t.Fatalf("point %d is %.0f m off", i, d)
		}
	}
	// the same line mirrored, and a road that isn't there, must not stand out
	neg := make([]float64, len(zs))
	for i := range zs {
		neg[i] = -zs[i]
	}
	if got, ok := FitToRoads(g, xs, neg, true); ok && got.Coverage >= 0.85 {
		t.Errorf("mirrored: %+v", got)
	}
	var ox, oz []float64
	other := winding(7777, 0, 0)
	for i := 0; i+1 < len(other); i += 2 {
		ox, oz = append(ox, float64(other[i])), append(oz, float64(other[i+1]))
	}
	if got, ok := FitToRoads(g, ox, oz, true); ok && got.Coverage >= 0.85 {
		t.Errorf("a road that isn't there: %+v", got)
	}
}

func TestOpenOutline(t *testing.T) {
	m := &TrackMap{Source: "position"}
	for i := 0; i <= 1000; i++ {
		m.X, m.Y = append(m.X, float32(i)*10), append(m.Y, float32(i%7))
	}
	o := MakeOutline(m, 320)
	if !o.Open || o.X[0] != 0 || o.X[len(o.X)-1] != 1000 {
		t.Errorf("open %v, from %d to %d", o.Open, o.X[0], o.X[len(o.X)-1])
	}
}

func TestSure(t *testing.T) {
	for _, c := range []struct {
		s    StageFit
		want bool
	}{
		{StageFit{Coverage: 0.995, Next: 0.288, Tight: 0.857, NextTight: 0.118}, true},  // Ransbysätter (driven)
		{StageFit{Coverage: 1, Next: 0.888, Tight: 1, NextTight: 0.534}, true},          // Monaco
		{StageFit{Coverage: 0.316, Next: 0.323, Tight: 0.136, NextTight: 0.129}, false}, // the other Munster
		{StageFit{Coverage: 0.97, Next: 0.95, Tight: 0.7, NextTight: 0.6}, false},       // a town where it fits everywhere
		{StageFit{Coverage: 0.84, Next: 0.1, Tight: 0.8, NextTight: 0.1}, false},
	} {
		if c.s.Sure() != c.want {
			t.Errorf("%+v", c.s)
		}
	}
}
