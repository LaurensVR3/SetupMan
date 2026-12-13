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
	osmURL       = "https://api.openstreetmap.org/api/0.6"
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
	ps, races, err := m.search(name, "")
	if err != nil || races > 0 {
		return ps, err
	}
	// A track can rank below streets and areas of the same name: "Sachsenring, Germany" gives an industrial area in
	// Zwickau and streets in Cologne, never the circuit. Nominatim's points of interest hold the circuit's grounds,
	// so they are asked once more and only their race tracks put in front.
	more, n, err := m.search(name, "poi")
	if err != nil || n == 0 {
		return ps, nil
	}
	return append(more[:n:n], ps...), nil
}

// search asks Nominatim (layer "" = everything); the race tracks come first, races says how many there are.
func (m *Maps) search(name, layer string) (ps []Place, races int, err error) {
	q := url.Values{"q": {name}, "format": {"jsonv2"}, "limit": {"5"}, "accept-language": {"en"}}
	if layer != "" {
		q.Set("layer", layer)
	}
	b, err := m.osmGet(nominatimURL + "?" + q.Encode())
	if err != nil {
		return nil, 0, err
	}
	return readSearch(b)
}

func readSearch(b []byte) ([]Place, int, error) {
	var rows []struct {
		Lat, Lon, Type string
		Name           string `json:"display_name"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, 0, err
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
	return append(race, other...), len(race), nil
}

// ErrBusy: OpenStreetMap's server is at capacity or can't be reached.
var ErrBusy = errors.New("OpenStreetMap's server is busy or can't be reached; try again later")

// osmPause is how long nothing is asked after a failed request: a busy server isn't helped by more requests.
const osmPause = 15 * time.Minute

// osmGet asks one thing at a time, at most once a second, and a server that failed nothing for a while (the
// others can still be asked).
func (m *Maps) osmGet(u string) ([]byte, error) { return m.osmGetWithin(u, m.Client.Timeout) }

func (m *Maps) osmGetWithin(u string, d time.Duration) ([]byte, error) {
	m.osmMu.Lock()
	defer m.osmMu.Unlock()
	host := u
	if p, err := url.Parse(u); err == nil {
		host = p.Host
	}
	if time.Now().Before(m.osmWait[host]) {
		return nil, ErrBusy
	}
	if d := time.Until(m.osmLast.Add(time.Second)); d > 0 {
		time.Sleep(d)
	}
	b, _, err := m.getWithin(u, d)
	m.osmLast = time.Now()
	if err != nil {
		if m.osmWait == nil {
			m.osmWait = map[string]time.Time{}
		}
		m.osmWait[host] = time.Now().Add(osmPause)
		return nil, fmt.Errorf("%w (%v)", ErrBusy, err)
	}
	return b, nil
}

// Raceways returns OpenStreetMap's race track lines within radius metres of a place (no lines: no error).
// From the map tiles first (issue #11): Overpass can refuse a whole internet address, and the way around it
// (waysDirect) gets only a dozen lines, too few for a track mapped in many pieces.
func (m *Maps) Raceways(p Place, radius float64) (telemetry.GeoTrack, error) {
	if g, err := m.tileWays(p, radius, raceClass); err == nil && len(g.Ways) > 0 {
		return g, nil // none in the tiles: OpenStreetMap itself may still have it (code review 2026-12-13)
	}
	dl := radius / 111320
	dk := dl / math.Cos(p.Lat*math.Pi/180)
	q := fmt.Sprintf("[out:json][timeout:20];way[highway=raceway](%.5f,%.5f,%.5f,%.5f);out geom;", p.Lat-dl, p.Lon-dk, p.Lat+dl, p.Lon+dk)
	b, err := m.osmGet(overpassURL + "?data=" + url.QueryEscape(q))
	if err == nil {
		if g, err := readWays(p, b); err == nil {
			return g, nil
		}
	}
	return m.waysDirect(p, dl, dk)
}

// Roads returns the ordinary roads within radius metres of a place, for rally stages and street circuits (D-238).
// From the map tiles; Overpass is only asked when those can't be reached.
func (m *Maps) Roads(p Place, radius float64) (telemetry.GeoTrack, error) {
	if g, err := m.roadTiles(p, radius); err == nil {
		return g, nil
	}
	return m.roadsOverpass(p, radius)
}

func (m *Maps) roadsOverpass(p Place, radius float64) (telemetry.GeoTrack, error) {
	dl := radius / 111320
	dk := dl / math.Cos(p.Lat*math.Pi/180)
	q := fmt.Sprintf(`[out:json][timeout:60];way[highway~"^(raceway|motorway|trunk|primary|secondary|tertiary|unclassified|residential|service|track|living_street|pedestrian|road)(_link)?$"](%.5f,%.5f,%.5f,%.5f);out geom;`, p.Lat-dl, p.Lon-dk, p.Lat+dl, p.Lon+dk)
	b, err := m.osmGetWithin(overpassURL+"?data="+url.QueryEscape(q), 90*time.Second) // longer than the 60 s the server may take
	if err != nil {
		return telemetry.GeoTrack{}, err
	}
	return readWaysMax(p, b, maxRoadPoints)
}

// waysDirect reads the race track lines without Overpass (D-232): Nominatim lists the race tracks in the area, and
// OpenStreetMap's own server gives each line. A handful of small requests, one a second.
func (m *Maps) waysDirect(p Place, dl, dk float64) (telemetry.GeoTrack, error) {
	g := telemetry.GeoTrack{Lat: p.Lat, Lon: p.Lon}
	b, err := m.osmGet(nominatimURL + "?" + url.Values{"q": {"[highway=raceway]"}, "format": {"jsonv2"}, "limit": {"40"}, "dedupe": {"0"}, "bounded": {"1"},
		"viewbox": {fmt.Sprintf("%.5f,%.5f,%.5f,%.5f", p.Lon-dk, p.Lat+dl, p.Lon+dk, p.Lat-dl)}}.Encode())
	if err != nil {
		return g, err
	}
	var rows []struct {
		OsmType string `json:"osm_type"`
		OsmID   int64  `json:"osm_id"`
		Type    string `json:"type"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return g, err
	}
	asked := 0
	for _, r := range rows {
		if r.OsmType != "way" || r.Type != "raceway" || asked == maxDirect {
			continue
		}
		asked++
		b, err := m.osmGet(fmt.Sprintf("%s/way/%d/full.json", osmURL, r.OsmID))
		if err != nil {
			return g, err
		}
		w, err := readWay(g, b)
		if err != nil {
			return g, err
		}
		if len(w) >= 4 {
			g.Ways = append(g.Ways, w)
		}
	}
	return g, nil
}

// maxDirect: at most this many lines are read one by one.
const maxDirect = 12

// readWay reads one line with its points, as the OpenStreetMap server gives it.
func readWay(g telemetry.GeoTrack, b []byte) ([]float32, error) {
	var r struct {
		Elements []struct {
			Type     string
			ID       int64
			Lat, Lon float64
			Nodes    []int64
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	at := map[int64][2]float64{}
	var line []int64
	for _, e := range r.Elements {
		switch e.Type {
		case "node":
			at[e.ID] = [2]float64{e.Lat, e.Lon}
		case "way":
			line = e.Nodes
		}
	}
	var w []float32
	for _, id := range line[:min(len(line), maxWayPoints)] {
		pt, ok := at[id]
		if !ok {
			continue
		}
		if e, n := g.EN(pt[0], pt[1]); math.Abs(e) < 40000 && math.Abs(n) < 40000 {
			w = append(w, float32(math.Round(e*10)/10), float32(math.Round(n*10)/10))
		}
	}
	return w, nil
}

const (
	maxWayPoints  = 60000
	maxRoadPoints = 400000
)

func readWays(p Place, b []byte) (telemetry.GeoTrack, error) { return readWaysMax(p, b, maxWayPoints) }

func readWaysMax(p Place, b []byte, most int) (telemetry.GeoTrack, error) {
	g := telemetry.GeoTrack{Lat: p.Lat, Lon: p.Lon}
	var r struct {
		Remark   string
		Error    string // e.g. the server refuses this internet address (seen on the rig 2026-12-13)
		Elements []struct {
			Geometry []struct{ Lat, Lon float64 }
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return g, err
	}
	if r.Error != "" {
		return g, fmt.Errorf("%w (%s)", ErrBusy, r.Error)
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
		if n += len(w); n > 2*most {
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
