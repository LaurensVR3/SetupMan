package maps3d

// Finding a track SetupMan ships no map of (modded AC tracks; spec D-208 Q-FB1): its place by coordinates
// or by name, and the race track lines OpenStreetMap has there. Only asked when the user opens 3D.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"setupman/internal/telemetry"
)

// Place is a point on the map.
type Place struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Name string  `json:"name,omitempty"`
}

var (
	nominatimURL = "https://nominatim.openstreetmap.org/search"
	overpassURL  = "https://overpass-api.de/api/interpreter"
)

var reNumber = regexp.MustCompile(`-?[0-9]+(?:[.,][0-9]+)?`)

// ParseCoord reads one coordinate as mod makers and people write it: 48° 00′ 30″ N, 56.9673° N, 48,37 N, -23.7.
func ParseCoord(s string) (float64, bool) {
	nums := reNumber.FindAllString(s, 4)
	if len(nums) == 0 || len(nums) > 3 {
		return 0, false
	}
	v, neg := 0.0, strings.HasPrefix(nums[0], "-")
	for i, n := range nums {
		f, err := strconv.ParseFloat(strings.Replace(strings.TrimPrefix(n, "-"), ",", ".", 1), 64)
		if err != nil {
			return 0, false
		}
		v += f / math.Pow(60, float64(i))
	}
	if neg || strings.ContainsAny(strings.ToUpper(s), "SW") {
		v = -v
	}
	return v, v >= -180 && v <= 180
}

// ParsePlace reads two coordinates (latitude, longitude).
func ParsePlace(lat, lon string) (Place, bool) {
	a, ok1 := ParseCoord(lat)
	b, ok2 := ParseCoord(lon)
	return Place{Lat: a, Lon: b}, ok1 && ok2 && math.Abs(a) <= 85 && (a != 0 || b != 0)
}

// Search finds places by name, the most likely first.
func (m *Maps) Search(name string) ([]Place, error) {
	b, err := m.osmGet(nominatimURL + "?" + url.Values{"q": {name}, "format": {"jsonv2"}, "limit": {"5"}, "accept-language": {"en"}}.Encode())
	if err != nil {
		return nil, err
	}
	return readSearch(b)
}

func readSearch(b []byte) ([]Place, error) {
	var rows []struct {
		Lat, Lon, Type string
		Name           string `json:"display_name"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	var race, other []Place
	for _, r := range rows {
		lat, e1 := strconv.ParseFloat(r.Lat, 64)
		lon, e2 := strconv.ParseFloat(r.Lon, 64)
		if e1 != nil || e2 != nil || math.Abs(lat) > 85 || math.Abs(lon) > 180 {
			continue
		}
		p := Place{Lat: lat, Lon: lon, Name: r.Name}
		if r.Type == "raceway" || r.Type == "track" || r.Type == "sports_centre" {
			race = append(race, p)
		} else {
			other = append(other, p)
		}
	}
	return append(race, other...), nil
}

// ErrBusy: OpenStreetMap's server is at capacity or can't be reached.
var ErrBusy = errors.New("OpenStreetMap's server is busy or can't be reached; try again later")

// osmPause is how long nothing is asked after a failed request: a busy server isn't helped by more requests.
const osmPause = 15 * time.Minute

// osmGet asks one thing at a time, at most once a second, and nothing for a while after a failure.
func (m *Maps) osmGet(u string) ([]byte, error) {
	m.osmMu.Lock()
	defer m.osmMu.Unlock()
	if time.Now().Before(m.osmWait) {
		return nil, ErrBusy
	}
	if d := time.Until(m.osmLast.Add(time.Second)); d > 0 {
		time.Sleep(d)
	}
	b, _, err := m.get(u)
	m.osmLast = time.Now()
	if err != nil {
		m.osmWait = time.Now().Add(osmPause)
		return nil, fmt.Errorf("%w (%v)", ErrBusy, err)
	}
	return b, nil
}

// Raceways returns OpenStreetMap's race track lines within radius metres of a place (no lines: no error).
func (m *Maps) Raceways(p Place, radius float64) (telemetry.GeoTrack, error) {
	dl := radius / 111320
	dk := dl / math.Cos(p.Lat*math.Pi/180)
	q := fmt.Sprintf("[out:json][timeout:20];way[highway=raceway](%.5f,%.5f,%.5f,%.5f);out geom;", p.Lat-dl, p.Lon-dk, p.Lat+dl, p.Lon+dk)
	b, err := m.osmGet(overpassURL + "?data=" + url.QueryEscape(q))
	if err != nil {
		return telemetry.GeoTrack{}, err
	}
	return readWays(p, b)
}

const maxWayPoints = 60000

func readWays(p Place, b []byte) (telemetry.GeoTrack, error) {
	g := telemetry.GeoTrack{Lat: p.Lat, Lon: p.Lon}
	var r struct {
		Remark   string
		Elements []struct {
			Geometry []struct{ Lat, Lon float64 }
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return g, err
	}
	if strings.Contains(r.Remark, "error") { // timed out: the answer can be incomplete
		return g, errors.New("OpenStreetMap could not answer completely")
	}
	n := 0
	for _, el := range r.Elements {
		var w []float32
		for _, pt := range el.Geometry {
			if e, nn := g.EN(pt.Lat, pt.Lon); math.Abs(e) < 40000 && math.Abs(nn) < 40000 {
				w = append(w, float32(math.Round(e*10)/10), float32(math.Round(nn*10)/10))
			}
		}
		if n += len(w); n > 2*maxWayPoints {
			return g, errors.New("too many lines")
		}
		if len(w) >= 4 {
			g.Ways = append(g.Ways, w)
		}
	}
	return g, nil
}

// Forget deletes the kept terrain and photos of a track that is placed elsewhere.
func (m *Maps) Forget(track string) error {
	dir, err := m.trackDir(track)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
