package maps3d

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseCoord(t *testing.T) {
	for in, want := range map[string]float64{
		"48° 00′ 30″ N": 48.008333, "73° 31′ 24″ W": -73.523333, "56.9673° N": 56.9673, "48,37 N": 48.37,
		"50.3356� N": 50.3356, "52.962324": 52.962324, "-23.7": -23.7, "38° 29′ 11″ S": -38.486389, `34° 50' 21\" N`: 34.839167,
	} {
		if v, ok := ParseCoord(in); !ok || math.Abs(v-want) > 1e-4 {
			t.Errorf("%q: %v %v", in, v, ok)
		}
	}
	if _, ok := ParsePlace("lat", "lon"); ok {
		t.Error("placeholder read as a place")
	}
}

// A server that is busy is asked once, then left alone; the other servers are used instead.
func TestDirectWhenOverpassDown(t *testing.T) {
	overpass := 0
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		overpass++
		http.Error(w, "at capacity", http.StatusBadGateway)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/way/7/full.json" {
			w.Write([]byte(`{"elements":[{"type":"node","id":1,"lat":50,"lon":5},{"type":"node","id":2,"lat":50.001,"lon":5},{"type":"way","id":7,"nodes":[2,1]}]}`))
			return
		}
		w.Write([]byte(`[{"osm_type":"way","osm_id":7,"type":"raceway","lat":"50","lon":"5"},{"osm_type":"way","osm_id":8,"type":"residential"}]`))
	}))
	defer good.Close()
	o, s, a, tu := overpassURL, nominatimURL, osmURL, tilesURL
	overpassURL, nominatimURL, osmURL, tilesURL = bad.URL, good.URL, good.URL, bad.URL+"/planet" // the map tiles can't be reached either
	defer func() { overpassURL, nominatimURL, osmURL, tilesURL = o, s, a, tu }()
	m := New(t.TempDir())
	for i := 0; i < 2; i++ {
		g, err := m.Raceways(Place{Lat: 50, Lon: 5}, 3000)
		if err != nil || len(g.Ways) != 1 || math.Abs(float64(g.Ways[0][1])-111.3) > 0.5 {
			t.Fatal(g, err)
		}
	}
	if overpass != 1 {
		t.Errorf("Overpass asked %d times", overpass)
	}
}

// A server that is busy is asked once, then left alone.
func TestBusyServerLeftAlone(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		http.Error(w, "at capacity", http.StatusBadGateway)
	}))
	defer srv.Close()
	o, s, tu := overpassURL, nominatimURL, tilesURL
	overpassURL, nominatimURL, tilesURL = srv.URL, srv.URL, srv.URL+"/planet"
	defer func() { overpassURL, nominatimURL, tilesURL = o, s, tu }()
	m := New(t.TempDir())
	for i := 0; i < 3; i++ {
		if _, err := m.Raceways(Place{Lat: 50, Lon: 5}, 3000); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
		if _, err := m.Search("x"); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Errorf("asked %d times", n)
	}
}

func TestReadWays(t *testing.T) {
	g, err := readWays(Place{Lat: 50, Lon: 5}, []byte(`{"elements":[{"geometry":[{"lat":50,"lon":5},{"lat":50.001,"lon":5}]},{"geometry":[{"lat":50,"lon":5}]}]}`))
	if err != nil || len(g.Ways) != 1 || math.Abs(float64(g.Ways[0][3])-111.3) > 0.5 {
		t.Error(g, err)
	}
	if _, err := readWays(Place{}, []byte(`{"remark":"runtime error: Query timed out","elements":[]}`)); err == nil {
		t.Error("an incomplete answer was accepted")
	}
	if _, err := readWays(Place{}, []byte(`{"error":"Your queries are banned"}`)); !errors.Is(err, ErrBusy) {
		t.Error("a refusal was read as no lines:", err)
	}
}

// The roads of an area can take the server longer than any other answer.
func TestRoadsWaitLonger(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Write([]byte(`{"elements":[{"geometry":[{"lat":60,"lon":13},{"lat":60.001,"lon":13.001}]}]}`))
	}))
	defer srv.Close()
	old := overpassURL
	overpassURL = srv.URL
	defer func() { overpassURL = old }()
	m := New(t.TempDir())
	m.Client.Timeout = 100 * time.Millisecond
	g, err := m.roadsOverpass(Place{Lat: 60, Lon: 13}, 5000)
	if err != nil || len(g.Ways) != 1 {
		t.Fatal(err, g.Ways)
	}
}
