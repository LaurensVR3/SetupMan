package library

// 3D for tracks without a shipped map (modded AC tracks, Q-FB1, D-222): the place comes from a shipped map
// with a similar name, the mod's coordinates or its name; whether it is right is decided only by a driven
// lap, which must really lie on OpenStreetMap's race track there.

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"log"
	"math"
	"regexp"
	"strings"

	"setupman/internal/game"
	"setupman/internal/maps3d"
	"setupman/internal/telemetry"
)

// Measured 2026-11-30 with the AI lines of the owner's AC tracks: right places cover 95 % of the line or more
// (an outdated layout 81 %), wrong ones 60 % at most, even when FitToGeo calls them good.
const (
	geoCoverage = 0.90
	geoLimit    = 15.0   // metres
	geoMinLap   = 1000.0 // metres: shorter or open pieces of track fit nearly everywhere
	geoMaxGap   = 150.0  // between the start and the end of the lap
	// D-330 (issue #16): a mod may be a few per cent larger or smaller than the real track ("geodetics")
	geoScaleMax = 0.03
	// a best effort needs at least this much of the lap on the track found by its coordinates or name
	geoApproxMin = 0.40
)

// GeoApprox: the track was placed as well as possible, not exactly (D-330): the lap doesn't lie on the real
// track found at the track's own coordinates or name. The view shows the game's own car positions there, with a
// warning.
type GeoApprox struct {
	Coverage float64 `json:"coverage"` // share of the lap within 15 m of the real track
	RMS      float64 `json:"rms"`      // metres: how far the closest 80 % of the lap lies from it
	Farthest float64 `json:"farthest"` // metres: the farthest point of the lap from it (up to 500)
}

// NotPlacedError: the track could not be placed; the view offers to enter the location.
type NotPlacedError struct{ Msg string }

func (e *NotPlacedError) Error() string { return e.Msg }

// keptGeo is a found track in the library (KV "tele-geo/<game>/<track>").
type keptGeo struct {
	Shipped string             `json:"shipped,omitempty"` // id of the shipped map
	Geo     telemetry.GeoTrack `json:"geo"`
	From    string             `json:"from"` // how it was found, shown in the view
	// Fit: placed on ordinary roads (D-238). It is kept, because placing again would need every road around.
	Fit *telemetry.GeoFit `json:"fit,omitempty"`
	// V 2: the lines are in the projection of D-242; before, on a flat Earth.
	V int `json:"v,omitempty"`
	// Scaled: the lap lies on the track only a little larger or smaller (D-330); Approx: placed as well as possible
	Scaled bool       `json:"scaled,omitempty"`
	Approx *GeoApprox `json:"approx,omitempty"`
}

func geoKV(gameID, track string) string { return "tele-geo/" + gameID + "/" + track }

// mapKey names a found track's folder of terrain.
func mapKey(gameID, track string) string {
	return fmt.Sprintf("%s_%08x", gameID, crc32.ChecksumIEEE([]byte(track)))
}

// keptGeoOf is what was found for a track (empty: nothing).
func (l *Library) keptGeoOf(gameID, track string) keptGeo {
	var k keptGeo
	if l.db != nil {
		if v, _ := l.db.GetKV(geoKV(gameID, strings.ToLower(track))); v != "" {
			json.Unmarshal([]byte(v), &k)
			if k.V < 2 && k.Shipped == "" {
				if k.Fit != nil { // placed on roads in the old projection: found again
					return keptGeo{}
				}
				k.Geo = k.Geo.FromFlat()
			}
		}
	}
	return k
}

// GeoOf returns a track's map (shipped or found earlier) and the name its terrain and photos are kept under.
// It never goes online.
func (l *Library) GeoOf(gameID, track string) (g telemetry.GeoTrack, key, from string, ok bool) {
	track = strings.ToLower(track)
	if g, ok := telemetry.Geo(track); ok {
		return g, track, "", true
	}
	if l.db == nil {
		return g, "", "", false
	}
	k := l.keptGeoOf(gameID, track)
	if k.Shipped != "" {
		g, ok := telemetry.Geo(k.Shipped)
		return g, k.Shipped, k.From, ok
	}
	return k.Geo, mapKey(gameID, track), k.From, len(k.Geo.Ways) > 0
}

// findGeo finds and keeps the map of a track the first time its 3D view is opened.
func (l *Library) findGeo(gameID, track string) error {
	c := &l.scene3D
	c.busy.Lock()
	defer c.busy.Unlock()
	if _, _, _, ok := l.GeoOf(gameID, track); ok {
		return nil // found by another request meanwhile
	}
	lines := l.geoLines(gameID, track)
	if len(lines) == 0 {
		return &NotPlacedError{"SetupMan can place this track on the map after a full lap with it running."}
	}
	name, country, lat, lon := l.trackPlace(gameID, track)
	for _, id := range shippedLike(track, name) {
		g, _ := telemetry.Geo(id)
		if placesTrack(g, lines) {
			return l.keepGeo(gameID, track, keptGeo{Shipped: id, From: "a map SetupMan ships"})
		}
	}
	key := gameID + "/" + track
	c.mu.Lock()
	msg := c.notFound[key]
	c.mu.Unlock()
	if msg != "" {
		return &NotPlacedError{msg}
	}
	if l.Maps == nil {
		return ErrNo3D
	}
	seen := 0
	var best *keptGeo // the best effort, when no place fits (D-330)
	try := func(p maps3d.Place, from string) (bool, error) {
		g, err := l.Maps.Raceways(p, searchRadius(lines))
		if err != nil {
			return false, err
		}
		if len(g.Ways) == 0 {
			return false, nil
		}
		seen++
		scaled, ok, approx := placeTrack(g, lines)
		if !ok {
			best = betterApprox(best, g, from, approx)
			return false, nil
		}
		return true, l.keepGeo(gameID, track, keptGeo{Geo: g, From: from, Scaled: scaled})
	}
	if lines[0].open() { // a rally stage: only on ordinary roads
		return l.findStage(gameID, track, name, lines)
	}
	if p, ok := maps3d.ParsePlace(lat, lon); ok {
		if done, err := try(p, "the track's own coordinates"); done || err != nil {
			return geoErr(err)
		}
		if done, err := l.tryRoads(gameID, track, p, lines, "the track's own coordinates"); done || err != nil {
			return geoErr(err)
		}
	}
	for _, q := range searchNames(name, country) {
		ps, err := l.Maps.Search(q)
		if err != nil {
			return geoErr(err)
		}
		for _, p := range ps[:min(len(ps), 2)] {
			if done, err := try(p, "its name: "+q); done || err != nil {
				return geoErr(err)
			}
		}
	}
	if done, err := l.tryNames(gameID, track, append(searchNames(name, country), stageNames(name)...), lines); done || err != nil { // a street circuit
		return geoErr(err)
	}
	if best != nil { // issue #16: as well as possible, with a warning in the view
		log.Printf("3D: %s placed as well as possible by %s: %.0f %% of the lap on the track, %.1f m", track, best.From, best.Approx.Coverage*100, best.Approx.RMS)
		return l.keepGeo(gameID, track, *best)
	}
	msg = "SetupMan could not find this track on OpenStreetMap. If it is a real track, enter its location."
	if seen > 0 {
		msg = "SetupMan found a race track for this name, but your lap does not lie on it (another layout, or another track). If it is a real track, enter its location."
	}
	c.mu.Lock()
	if c.notFound == nil {
		c.notFound = map[string]string{}
	}
	c.notFound[key] = msg
	c.mu.Unlock()
	return &NotPlacedError{msg}
}

// betterApprox is the better of two best efforts: the one with more of the lap on the track (D-330).
func betterApprox(best *keptGeo, g telemetry.GeoTrack, from string, approx *GeoApprox) *keptGeo {
	if approx != nil && (best == nil || approx.Coverage > best.Approx.Coverage) {
		return &keptGeo{Geo: g, From: from, Approx: approx}
	}
	return best
}

func geoErr(err error) error {
	if errors.Is(err, maps3d.ErrBusy) {
		log.Printf("3D: %v", err)
		return &NotPlacedError{"OpenStreetMap is busy or can't be reached. Try again later; once found, the track's map is kept on this PC."}
	}
	return err
}

// PlaceTrack places a track where the user says: coordinates or a name. Empty: look it up again.
// The track must lie there (as for the automatic search); if not, nothing changes.
func (l *Library) PlaceTrack(gameID, track, where string) error {
	track = strings.ToLower(track)
	if _, shipped := telemetry.Geo(track); shipped || l.db == nil || l.Maps == nil {
		return ErrNo3D
	}
	where = strings.TrimSpace(where)
	c := &l.scene3D
	if where == "" {
		old, _ := l.db.GetKV(geoKV(gameID, track))
		fit, _ := l.db.GetKV("tele-3d/" + gameID + "/" + track)
		l.dropGeo(gameID, track)
		err := l.findGeo(gameID, track)
		if err != nil && old != "" { // not found now (e.g. the server is busy): keep what worked
			l.db.SetKV(geoKV(gameID, track), old)
			l.db.SetKV("tele-3d/"+gameID+"/"+track, fit)
		}
		return err
	}
	lines := l.geoLines(gameID, track)
	if len(lines) == 0 {
		return &NotPlacedError{"SetupMan can place this track on the map after a full lap with it running."}
	}
	ps := []maps3d.Place{}
	from := "the location you entered"
	if p, ok := readPlace(where); ok {
		ps = append(ps, p)
	} else {
		var err error
		if ps, err = l.Maps.Search(where); err != nil {
			return geoErr(err)
		}
		from = "the name you entered: " + where
	}
	var best *keptGeo // the best effort, when no place fits (D-330)
	for _, p := range ps[:min(len(ps), 3)] {
		if lines[0].open() {
			break
		}
		g, err := l.Maps.Raceways(p, searchRadius(lines))
		if err != nil {
			return geoErr(err)
		}
		if len(g.Ways) == 0 {
			continue
		}
		c.busy.Lock()
		scaled, ok, approx := placeTrack(g, lines)
		c.busy.Unlock()
		if ok {
			l.dropGeo(gameID, track)
			return l.keepGeo(gameID, track, keptGeo{Geo: g, From: from, Scaled: scaled})
		}
		best = betterApprox(best, g, from, approx)
	}
	for _, p := range ps[:min(len(ps), 2)] {
		c.busy.Lock()
		done, err := l.tryRoads(gameID, track, p, lines, from)
		c.busy.Unlock()
		if done || err != nil {
			return geoErr(err)
		}
	}
	if best != nil { // issue #16: as well as possible, with a warning in the view
		l.dropGeo(gameID, track)
		return l.keepGeo(gameID, track, *best)
	}
	return &NotPlacedError{"Your laps do not lie on a race track or on roads near that location, so nothing was changed."}
}

var rePair = regexp.MustCompile(`^\s*(-?[0-9]+\.?[0-9]*[^,;]*?)\s*[,;]\s*(-?[0-9].*)$`)

// readPlace reads "latitude, longitude", as map sites copy them.
func readPlace(s string) (maps3d.Place, bool) {
	m := rePair.FindStringSubmatch(s)
	if m == nil {
		return maps3d.Place{}, false
	}
	return maps3d.ParsePlace(m[1], m[2])
}

func (l *Library) keepGeo(gameID, track string, k keptGeo) error {
	k.V = 2
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return l.db.SetKV(geoKV(gameID, track), string(b))
}

// dropGeo forgets where a track lies, with its placement and terrain.
func (l *Library) dropGeo(gameID, track string) {
	c := &l.scene3D
	l.db.SetKV(geoKV(gameID, track), "")
	l.db.SetKV("tele-3d/"+gameID+"/"+track, "")
	if l.Maps != nil {
		l.Maps.Forget(mapKey(gameID, track)) // its own folder; a shipped map's is left alone
	}
	c.mu.Lock()
	delete(c.scenes, gameID+"/"+track)
	delete(c.notFound, gameID+"/"+track)
	c.failed = map[string]bool{}
	c.mu.Unlock()
}

// geoLine is a lap's line to place a track with. Exact: the game's own coordinates.
type geoLine struct {
	x, z  []float64
	exact bool
}

func (ln geoLine) length() float64 {
	d := 0.0
	for i := 1; i < len(ln.x); i++ {
		d += math.Hypot(ln.x[i]-ln.x[i-1], ln.z[i]-ln.z[i-1])
	}
	return d
}

// geoLines returns up to two laps: with the car position when there are any, else calculated.
func (l *Library) geoLines(gameID, track string) []geoLine {
	if l.db == nil {
		return nil
	}
	rows, err := l.db.TelemetryTrackLaps(gameID, "", track)
	if err != nil {
		return nil
	}
	rows = rows[:min(len(rows), 40)]
	var out []geoLine
	for _, r := range rows {
		if p := l.lapPositions(r.FileID, r.N); p != nil {
			out = append(out, geoLine{floats64(p.x), floats64(p.z), true})
			if len(out) == 2 {
				break
			}
		}
	}
	for _, r := range rows {
		if len(out) > 0 {
			break
		}
		if m := l.lapMap(r.FileID, r.N); m != nil && len(m.X) >= 50 && r.DistM > 500 && float64(m.Dist[len(m.Dist)-1]) > r.DistM*0.95 {
			out = append(out, geoLine{floats64(m.X), floats64(m.Y), false})
		}
	}
	return out
}

func floats64[T ~[]float32](v T) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		out[i] = float64(v[i])
	}
	return out
}

// placesTrack: one of the laps really lies on the lines of g.
func placesTrack(g telemetry.GeoTrack, lines []geoLine) bool {
	for _, ln := range lines {
		f, ok := telemetry.FitToGeo(g, ln.x, ln.z, false)
		if !ok {
			log.Printf("3D: lap fits no place on these lines (best %.1f m off; up to 6 m counts)", f.RMS)
		}
		if ok && liesOn(g, f, ln) {
			return true
		}
	}
	return false
}

// placeTrack is placesTrack for a place found from the track's own coordinates or name, or entered by the user
// (D-330): ok when a lap lies on the lines as it is, or only a few per cent larger or smaller (scaled). When none
// does, approx is the best effort (nil: not even that, the lap hardly touches the lines).
func placeTrack(g telemetry.GeoTrack, lines []geoLine) (scaled, ok bool, approx *GeoApprox) {
	if placesTrack(g, lines) {
		return false, true, nil
	}
	for _, ln := range lines {
		f, fits := telemetry.FitToGeo(g, ln.x, ln.z, true)
		if fits && math.Abs(f.Scale-1) <= geoScaleMax && liesOn(g, f, ln) {
			log.Printf("3D: the game's track is %.1f %% %s than the real one", math.Abs(1/f.Scale-1)*100, map[bool]string{true: "larger", false: "smaller"}[f.Scale < 1])
			return true, true, nil
		}
	}
	for _, ln := range lines {
		f, _ := telemetry.FitToGeo(g, ln.x, ln.z, false) // the game's own size: its positions as they are
		if math.IsInf(f.RMS, 1) || f.Points == 0 || !shapeOK(f, ln) {
			continue
		}
		if c := g.Coverage(f, ln.x, ln.z, geoLimit); c >= geoApproxMin && (approx == nil || c > approx.Coverage) {
			approx = &GeoApprox{Coverage: c, RMS: f.RMS, Farthest: g.Farthest(f, ln.x, ln.z, 500)}
		}
	}
	return false, false, approx
}

// shapeOK: the lap can be placed at all: a whole lap, and not mirrored when it is the game's own positions.
func shapeOK(f telemetry.GeoFit, ln geoLine) bool {
	if ln.exact && !f.Mirror {
		return false
	}
	n := len(ln.x) - 1
	return n >= 1 && ln.length() >= geoMinLap && math.Hypot(ln.x[0]-ln.x[n], ln.z[0]-ln.z[n]) <= geoMaxGap
}

// liesOn: nearly the whole lap lies on the lines, and the track isn't mirrored (the Assetto games' axes are
// always mirrored against the map).
func liesOn(g telemetry.GeoTrack, f telemetry.GeoFit, ln geoLine) bool {
	if !shapeOK(f, ln) {
		return false
	}
	c := g.Coverage(f, ln.x, ln.z, geoLimit)
	log.Printf("3D: lap fits a place at %.1f m, %.0f %% of it lies on the track", f.RMS, c*100)
	return c >= geoCoverage
}

// searchRadius: far enough to hold the whole track when the place lies somewhere on it.
func searchRadius(lines []geoLine) float64 {
	long := 0.0
	for _, ln := range lines {
		long = max(long, ln.length())
	}
	return max(3000, min(9000, long/2.5))
}

// trackPlace is what the game knows about where a track is.
func (l *Library) trackPlace(gameID, track string) (name, country, lat, lon string) {
	g := l.game(gameID)
	if p, ok := g.(game.TrackPlacer); ok {
		country, lat, lon = p.TrackPlace(track)
	}
	if n, ok := g.(game.Namer); ok {
		name = n.TrackName(track)
	}
	if name == "" {
		name = track
	}
	return
}

var (
	reWord     = regexp.MustCompile(`[^a-z0-9]+`)
	reNameTail = regexp.MustCompile(`(?i)\s*(\(.*?\)|\[.*|\b(19|20)\d\d\b|\blfm\b)`)
)

// geoAlias: other names of shipped maps.
var geoAlias = map[string]string{"cota": "americas", "red_bull_ring": "spielberg", "valencia": "ricardotormo"}

// shippedLike lists shipped maps whose name occurs in the track's folder or name (at most three).
func shippedLike(track, name string) []string {
	hay := reWord.ReplaceAllString(strings.ToLower(track), "") + " " + reWord.ReplaceAllString(strings.ToLower(name), "")
	var out []string
	for _, id := range telemetry.GeoIDs() {
		if strings.Contains(hay, strings.ReplaceAll(id, "_", "")) || (geoAlias[id] != "" && strings.Contains(hay, geoAlias[id])) {
			out = append(out, id)
		}
	}
	return out[:min(len(out), 3)]
}

// searchNames are the names to look a track up by.
func searchNames(name, country string) []string {
	n := strings.TrimSpace(reNameTail.ReplaceAllString(name, " "))
	n = strings.Join(strings.Fields(strings.ReplaceAll(n, "_", " ")), " ")
	if n == "" {
		return nil
	}
	if country == "" || strings.EqualFold(country, "YourCountry") {
		return []string{n + " circuit"}
	}
	return []string{n + ", " + country, n + " circuit, " + country}
}
