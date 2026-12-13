package maps3d

// Roads from vector map tiles (D-243). Overpass, which answers questions about the map, is often at capacity;
// these are ready-made files. OpenFreeMap allows apps to download them: at most 3,000 tiles and 50 MB at a time and
// 4 at once, with a User-Agent naming the app, started by the user (here: opening 3D of a track not known yet).

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"

	"setupman/internal/telemetry"
)

// TilesCredit must be shown with roads from the tiles.
const TilesCredit = "Roads: OpenFreeMap © OpenMapTiles, data from OpenStreetMap"

var tilesURL = "https://tiles.openfreemap.org/planet" // TileJSON: names the current tiles

const (
	roadZoom     = 14 // the zoom with every road and forest track
	maxRoadTiles = 1200
	maxRoadBytes = 40 << 20
	tilesAtOnce  = 4
)

// roadClass: the road kinds a car can drive. Not: railways, ferries, footpaths.
var roadClass = map[string]bool{"motorway": true, "trunk": true, "primary": true, "secondary": true, "tertiary": true,
	"minor": true, "service": true, "track": true, "raceway": true, "busway": true, "unclassified": true, "residential": true}

// roadTiles returns the roads within radius metres of a place from the map tiles.
func (m *Maps) roadTiles(p Place, radius float64) (telemetry.GeoTrack, error) {
	return m.tileWays(p, radius, roadClass)
}

// raceClass: only race tracks (issue #11).
var raceClass = map[string]bool{"raceway": true}

// tileWays returns the lines of the given kinds within radius metres of a place from the map tiles.
func (m *Maps) tileWays(p Place, radius float64, classes map[string]bool) (telemetry.GeoTrack, error) {
	g := telemetry.GeoTrack{Lat: p.Lat, Lon: p.Lon}
	b, err := m.osmGet(tilesURL)
	if err != nil {
		return g, err
	}
	var tj struct{ Tiles []string }
	if json.Unmarshal(b, &tj) != nil || len(tj.Tiles) == 0 || !strings.HasPrefix(tj.Tiles[0], strings.TrimSuffix(tilesURL, "/planet")+"/") {
		return g, fmt.Errorf("%w (map tiles)", ErrBusy)
	}
	la0, lo0 := g.LatLon(-radius, -radius)
	la1, lo1 := g.LatLon(radius, radius)
	x0, y1 := mercPixel(la0, lo0, roadZoom)
	x1, y0 := mercPixel(la1, lo1, roadZoom)
	var want []Tile
	for y := int(y0 / 256); y <= int(y1/256); y++ {
		for x := int(x0 / 256); x <= int(x1/256); x++ {
			want = append(want, Tile{roadZoom, x & (1<<roadZoom - 1), y})
		}
	}
	if len(want) > maxRoadTiles {
		return g, errors.New("the area is too large")
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		total int
		first error
		jobs  = make(chan Tile)
	)
	stop := func() bool { mu.Lock(); defer mu.Unlock(); return first != nil }
	fail := func(err error) {
		mu.Lock()
		if first == nil {
			first = err
		}
		mu.Unlock()
	}
	for i := 0; i < tilesAtOnce; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				if stop() {
					continue
				}
				b, err := m.tile(strings.NewReplacer("{z}", fmt.Sprint(t.Z), "{x}", fmt.Sprint(t.X), "{y}", fmt.Sprint(t.Y)).Replace(tj.Tiles[0]))
				if err != nil {
					fail(fmt.Errorf("%w (map tiles: %v)", ErrBusy, err))
					continue
				}
				ways, err := readRoads(b, t, g, classes)
				if err != nil {
					fail(err)
					continue
				}
				mu.Lock()
				g.Ways = append(g.Ways, ways...)
				total += len(b)
				over := total > maxRoadBytes
				mu.Unlock()
				if over {
					fail(errors.New("the area is too large"))
				}
			}
		}()
	}
	for _, t := range want {
		jobs <- t
	}
	close(jobs)
	wg.Wait()
	return g, first
}

// tile fetches one tile; an empty one (sea) has no content.
func (m *Maps) tile(u string) ([]byte, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 204 || resp.StatusCode == 404 {
		return nil, nil
	}
	if resp.StatusCode != 200 {
		return nil, errors.New(resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		return b, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(gz, 16<<20))
}

var errTile = errors.New("a map tile could not be read")

// fields walks a protobuf message: f gets every field's number, its value (varint) or its bytes.
func fields(b []byte, f func(num int, v uint64, data []byte) error) error {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return errTile
		}
		b = b[n:]
		var v uint64
		var data []byte
		switch key & 7 {
		case 0:
			if v, n = binary.Uvarint(b); n <= 0 {
				return errTile
			}
			b = b[n:]
		case 1:
			if len(b) < 8 {
				return errTile
			}
			b = b[8:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return errTile
			}
			data, b = b[n:n+int(l)], b[n+int(l):]
		case 5:
			if len(b) < 4 {
				return errTile
			}
			b = b[4:]
		default:
			return errTile
		}
		if err := f(int(key>>3), v, data); err != nil {
			return err
		}
	}
	return nil
}

// readRoads reads the roads of a vector tile (layer "transportation") as E, N lines.
func readRoads(b []byte, t Tile, g telemetry.GeoTrack, classes map[string]bool) (out [][]float32, err error) {
	err = fields(b, func(num int, _ uint64, layer []byte) error {
		if num != 3 {
			return nil
		}
		name, extent := "", 4096.0
		var keys, vals []string
		var feats [][]byte
		if err := fields(layer, func(num int, v uint64, data []byte) error {
			switch num {
			case 1:
				name = string(data)
			case 2:
				feats = append(feats, data)
			case 3:
				keys = append(keys, string(data))
			case 4:
				s := ""
				if err := fields(data, func(num int, _ uint64, d []byte) error {
					if num == 1 {
						s = string(d)
					}
					return nil
				}); err != nil {
					return err
				}
				vals = append(vals, s)
			case 5:
				extent = float64(v)
			}
			return nil
		}); err != nil {
			return err
		}
		if name != "transportation" || extent <= 0 {
			return nil
		}
		for _, ft := range feats {
			class, geom, kind := "", []byte(nil), uint64(0)
			if err := fields(ft, func(num int, v uint64, data []byte) error {
				switch num {
				case 2:
					for k := true; len(data) > 0; k = !k {
						ki, n := binary.Uvarint(data)
						if n <= 0 {
							return errTile
						}
						vi, n2 := binary.Uvarint(data[n:])
						if n2 <= 0 {
							return errTile
						}
						data = data[n+n2:]
						if ki < uint64(len(keys)) && keys[ki] == "class" && vi < uint64(len(vals)) {
							class = vals[vi]
						}
					}
				case 3:
					kind = v
				case 4:
					geom = data
				}
				return nil
			}); err != nil {
				return err
			}
			if kind != 2 || !classes[strings.TrimSuffix(class, "_construction")] {
				continue
			}
			var w []float32
			x, y := 0, 0
			for len(geom) > 0 {
				cmd, n := binary.Uvarint(geom)
				if n <= 0 {
					return errTile
				}
				geom = geom[n:]
				id, count := cmd&7, int(cmd>>3)
				if id == 7 {
					continue
				}
				for ; count > 0; count-- {
					dx, n := binary.Uvarint(geom)
					if n <= 0 {
						return errTile
					}
					dy, n2 := binary.Uvarint(geom[n:])
					if n2 <= 0 {
						return errTile
					}
					geom = geom[n+n2:]
					x += int(int64(dx>>1) ^ -int64(dx&1))
					y += int(int64(dy>>1) ^ -int64(dy&1))
					if id == 1 {
						if len(w) >= 4 {
							out = append(out, w)
						}
						w = nil
					}
					lat, lon := tileLatLon(t.Z, float64(t.X)+float64(x)/extent, float64(t.Y)+float64(y)/extent)
					e, nn := g.EN(lat, lon)
					w = append(w, float32(math.Round(e*100)/100), float32(math.Round(nn*100)/100))
				}
			}
			if len(w) >= 4 {
				out = append(out, w)
			}
		}
		return nil
	})
	return out, err
}
