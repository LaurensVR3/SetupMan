package telemetry

import (
	"math"
	"testing"
)

func TestProjection(t *testing.T) {
	// the length of the meridian, known for GRS80
	for _, c := range []struct{ lat, n float64 }{{0, 0}, {45, 4984944.378}, {89.9999999, 10001965.718}} {
		if _, n := tmForward(c.lat, 13, 13); math.Abs(n-c.n) > 0.02 {
			t.Errorf("latitude %v: %.3f, want %.3f", c.lat, n, c.n)
		}
	}
	// a degree of longitude on the equator
	if e, _ := tmForward(0, 0.1, 0); math.Abs(e-0.1*math.Pi/180*ellA) > 0.02 {
		t.Error(e)
	}
	for _, g := range []GeoTrack{{Lat: 60.0367, Lon: 13.2407}, {Lat: -37.5, Lon: 143.9}, {Lat: 0.2, Lon: -78}, {Lat: 22.2, Lon: 113.55}} {
		for _, p := range [][2]float64{{0, 0}, {12000, -9000}, {-400.5, 15000}} {
			lat, lon := g.LatLon(p[0], p[1])
			e, n := g.EN(lat, lon)
			if math.Hypot(e-p[0], n-p[1]) > 0.001 {
				t.Errorf("%v %v came back as %.4f %.4f", g, p, e, n)
			}
		}
	}
	// true to scale in every direction: a degree of latitude and of longitude at 60 degrees, from the radii of curvature
	g := GeoTrack{Lat: 60, Lon: 13}
	s := math.Sin(60 * math.Pi / 180)
	e2 := ellE * ellE
	nu, rho := ellA/math.Sqrt(1-e2*s*s), ellA*(1-e2)/math.Pow(1-e2*s*s, 1.5)
	_, n := g.EN(60.01, 13)
	e, _ := g.EN(60, 13.01)
	if math.Abs(n-rho*0.01*math.Pi/180) > 0.1 || math.Abs(e-nu*math.Cos(60*math.Pi/180)*0.01*math.Pi/180) > 0.1 {
		t.Errorf("not true to scale: %.2f %.2f", e, n)
	}
}

func TestFromFlat(t *testing.T) {
	g := GeoTrack{Lat: 60, Lon: 13, Ways: [][]float32{{6000, 6000}}}
	w := g.FromFlat().Ways[0]
	if d := math.Hypot(float64(w[0])-6000, float64(w[1])-6000); d < 5 || d > 40 { // the error that was made
		t.Errorf("%v: %.1f m", w, d)
	}
}
