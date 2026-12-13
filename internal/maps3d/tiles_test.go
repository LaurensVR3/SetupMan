package maps3d

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"setupman/internal/telemetry"
)

func field(num int, data []byte) []byte {
	b := binary.AppendUvarint(nil, uint64(num<<3|2))
	return append(binary.AppendUvarint(b, uint64(len(data))), data...)
}

func num(n int, v uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(n<<3)), v)
}

func line(class int, pts ...[2]int) []byte {
	zz := func(v int) uint64 { return uint64(v<<1) ^ uint64(v>>63) }
	var g []byte
	x, y := 0, 0
	for i, p := range pts {
		if i == 0 {
			g = binary.AppendUvarint(g, 1|1<<3)
		} else if i == 1 {
			g = binary.AppendUvarint(g, uint64(2|(len(pts)-1)<<3))
		}
		g = binary.AppendUvarint(binary.AppendUvarint(g, zz(p[0]-x)), zz(p[1]-y))
		x, y = p[0], p[1]
	}
	return append(append(field(2, []byte{0, byte(class)}), num(3, 2)...), field(4, g)...)
}

func tile(feats ...[]byte) []byte {
	l := field(1, []byte("transportation"))
	for _, f := range feats {
		l = append(l, field(2, f)...)
	}
	l = append(l, field(3, []byte("class"))...)
	for _, v := range []string{"minor", "rail", "track", "raceway"} {
		l = append(l, field(4, field(1, []byte(v)))...)
	}
	l = append(l, num(5, 4096)...)
	return append(field(3, field(1, []byte("water"))), field(3, l)...)
}

func TestReadRoads(t *testing.T) {
	g := telemetry.GeoTrack{Lat: 60.0367, Lon: 13.2407}
	px, py := mercPixel(g.Lat, g.Lon, 14)
	tl := Tile{14, int(px / 256), int(py / 256)}
	ways, err := readRoads(tile(line(0, [2]int{0, 0}, [2]int{4096, 0}, [2]int{4096, 4096}), line(1, [2]int{0, 0}, [2]int{9, 9}), line(2, [2]int{-5, 7}, [2]int{50, 60})), tl, g, roadClass)
	if err != nil || len(ways) != 2 || len(ways[0]) != 6 {
		t.Fatal(err, ways) // the railway is left out
	}
	lat, lon := tileLatLon(14, float64(tl.X)+1, float64(tl.Y)+1)
	e, n := g.EN(lat, lon)
	if math.Hypot(float64(ways[0][4])-e, float64(ways[0][5])-n) > 0.02 {
		t.Error(ways[0], e, n)
	}
	if race, err := readRoads(tile(line(0, [2]int{0, 0}, [2]int{9, 9}), line(3, [2]int{0, 0}, [2]int{50, 60})), tl, g, raceClass); err != nil || len(race) != 1 {
		t.Error(err, race) // race tracks only (issue #11)
	}
	good := tile(line(0, [2]int{0, 0}, [2]int{4096, 0}))
	for i := range good { // a cut-off tile is an error or fewer roads, never a crash
		readRoads(good[:i], tl, g, roadClass)
	}
	if _, err := readRoads([]byte{0xff, 0xff, 0xff}, tl, g, roadClass); err == nil {
		t.Error("rubbish was accepted")
	}
}

func TestRoadsFromTiles(t *testing.T) {
	var tiles, over atomic.Int32
	fail := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/planet":
			fmt.Fprintf(w, `{"tiles":["%s/planet/x/{z}/{x}/{y}.pbf"]}`, srv.URL)
		case strings.HasSuffix(r.URL.Path, ".pbf"):
			if tiles.Add(1); fail {
				http.Error(w, "no", 503)
				return
			}
			if r.Header.Get("User-Agent") != userAgent {
				t.Error("no name")
			}
			w.Write(tile(line(0, [2]int{0, 0}, [2]int{4096, 4096})))
		default:
			over.Add(1)
			w.Write([]byte(`{"elements":[{"geometry":[{"lat":60,"lon":13},{"lat":60.001,"lon":13.001}]}]}`))
		}
	}))
	defer srv.Close()
	a, b := tilesURL, overpassURL
	tilesURL, overpassURL = srv.URL+"/planet", srv.URL+"/over"
	defer func() { tilesURL, overpassURL = a, b }()
	m := New(t.TempDir())
	g, err := m.Roads(Place{Lat: 60, Lon: 13}, 3000)
	if err != nil || len(g.Ways) != int(tiles.Load()) || len(g.Ways) < 16 || over.Load() != 0 {
		t.Fatal(err, len(g.Ways), tiles.Load(), over.Load())
	}
	fail = true // the tiles can't be reached: Overpass is asked
	if g, err := m.Roads(Place{Lat: 60, Lon: 13}, 3000); err != nil || len(g.Ways) != 1 || over.Load() != 1 {
		t.Error(err, len(g.Ways), over.Load())
	}
	if _, err := m.roadTiles(Place{Lat: 60, Lon: 13}, 3000); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
	if _, err := m.roadTiles(Place{Lat: 60, Lon: 13}, 60000); err == nil {
		t.Error("a huge area was asked")
	}
}

// Tiles without a race track: OpenStreetMap itself is still asked (code review 2026-12-13), as before D-326.
func TestRacewaysNotInTiles(t *testing.T) {
	var over atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/planet":
			fmt.Fprintf(w, `{"tiles":["%s/planet/x/{z}/{x}/{y}.pbf"]}`, srv.URL)
		case strings.HasSuffix(r.URL.Path, ".pbf"):
			w.Write(tile(line(0, [2]int{0, 0}, [2]int{4096, 4096}))) // an ordinary road only
		default:
			over.Add(1)
			w.Write([]byte(`{"elements":[{"geometry":[{"lat":60,"lon":13},{"lat":60.001,"lon":13.001}]}]}`))
		}
	}))
	defer srv.Close()
	a, b := tilesURL, overpassURL
	tilesURL, overpassURL = srv.URL+"/planet", srv.URL+"/over"
	defer func() { tilesURL, overpassURL = a, b }()
	g, err := New(t.TempDir()).Raceways(Place{Lat: 60, Lon: 13}, 3000)
	if err != nil || len(g.Ways) != 1 || over.Load() != 1 {
		t.Fatal(err, len(g.Ways), over.Load())
	}
}
