package library

import (
	"math"
	"testing"

	"setupman/internal/maps3d"
	"setupman/internal/telemetry"
)

// gameLine makes a lap in game coordinates (mirrored, turned, shifted) from the longest line of a shipped map.
func gameLine(id string, mirror bool) geoLine {
	g, _ := telemetry.Geo(id)
	var w []float32
	for _, x := range g.Ways {
		if len(x) > len(w) {
			w = x
		}
	}
	ln := geoLine{exact: true}
	c, s := math.Cos(0.7), math.Sin(0.7)
	for i := 0; i+3 < len(w); i += 2 {
		for k := 0; k < 4; k++ {
			t := float64(k) / 4
			e := float64(w[i])*(1-t) + float64(w[i+2])*t
			n := float64(w[i+1])*(1-t) + float64(w[i+3])*t
			x, z := c*e-s*n+120, s*e+c*n-340
			if mirror {
				z = -z
			}
			ln.x, ln.z = append(ln.x, x), append(ln.z, z)
		}
	}
	return ln
}

// loop makes a made-up closed circuit of about 3 km, as map lines and as a lap in game coordinates.
func loop(a, b float64, mirror bool) (telemetry.GeoTrack, geoLine) {
	var w []float32
	ln := geoLine{exact: true}
	c, s := math.Cos(0.7), math.Sin(0.7)
	for i := 0; i <= 720; i++ {
		th := float64(i) * math.Pi / 360
		r := 400 * (1 + a*math.Sin(2*th) + b*math.Cos(3*th))
		e, n := r*math.Cos(th), r*math.Sin(th)
		w = append(w, float32(e), float32(n))
		x, z := c*e-s*n+120, s*e+c*n-340
		if mirror {
			z = -z
		}
		ln.x, ln.z = append(ln.x, x), append(ln.z, z)
	}
	return telemetry.GeoTrack{Lat: 50, Lon: 5, Ways: [][]float32{w}}, ln
}

// A track is only placed where its whole lap really lies, and never mirrored.
func TestPlacesTrack(t *testing.T) {
	g, lap := loop(0.3, 0.2, true)
	if !placesTrack(g, []geoLine{lap}) {
		t.Error("the right place was refused")
	}
	_, flipped := loop(0.3, 0.2, false)
	if placesTrack(g, []geoLine{flipped}) {
		t.Error("a mirrored track was accepted")
	}
	_, other := loop(0.05, 0.35, true)
	if placesTrack(g, []geoLine{other}) {
		t.Error("another track was accepted")
	}
	zolder, _ := telemetry.Geo("zolder")
	if placesTrack(zolder, []geoLine{gameLine("spa", true)}) { // fits Zolder for 91 %
		t.Error("a piece of Spa was placed at Zolder")
	}
}

func TestGeoNames(t *testing.T) {
	if v := shippedLike("rt_hungaroring", "Hungaroring"); len(v) != 1 || v[0] != "hungaroring" {
		t.Error(v)
	}
	if v := shippedLike("fn_barcelona", "Barcelona 2023"); len(v) != 1 || v[0] != "barcelona" {
		t.Error(v)
	}
	if v := shippedLike("rt_autodrom_most", "Autodrom Most 2024"); len(v) != 0 {
		t.Error(v)
	}
	if v := searchNames("Autodrom Most 2024 (chicane)", "Czech Republic"); v[0] != "Autodrom Most, Czech Republic" {
		t.Error(v)
	}
	if v := searchNames("Karting_Genk", "YourCountry"); len(v) != 1 || v[0] != "Karting Genk circuit" {
		t.Error(v)
	}
	if p, ok := readPlace("50.5194, 13.6022"); !ok || math.Abs(p.Lat-50.5194) > 1e-6 || math.Abs(p.Lon-13.6022) > 1e-6 {
		t.Error(p, ok)
	}
	if p, ok := readPlace("-33.4394, 149.5578"); !ok || p.Lat > 0 {
		t.Error(p, ok)
	}
	if _, ok := readPlace("Autodrom Most, Czechia"); ok {
		t.Error("a name was read as coordinates")
	}
}

// Searching again without a result keeps the location that worked.
func TestSearchAgainKeepsLocation(t *testing.T) {
	l, _ := newLib(t, &fakeGame{})
	l.Apply()
	l.Maps = maps3d.New(t.TempDir())
	g, _ := loop(0.3, 0.2, true)
	if err := l.keepGeo("ac", "mymod", keptGeo{Geo: g, From: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := l.PlaceTrack("ac", "mymod", ""); err == nil {
		t.Fatal("found without a lap")
	}
	if _, key, from, ok := l.GeoOf("ac", "MyMod"); !ok || from != "test" || key != mapKey("ac", "mymod") {
		t.Error("the location was lost")
	}
}
