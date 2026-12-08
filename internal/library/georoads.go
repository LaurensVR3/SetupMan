package library

// Rally stages and street circuits in 3D (D-238): placed on ordinary roads.

import (
	"encoding/json"
	"log"
	"math"
	"sort"
	"strings"

	"setupman/internal/game"
	"setupman/internal/maps3d"
	"setupman/internal/telemetry"
)

// Measured 2026-12-01 with a driven stage of 12.6 km and every road in 400 km²: the right place covers 99.5 % of
// the line at 2.5 m, the next best place 28 %, the line mirrored (which can't be right) 27.7 %.
const (
	roadCoverage = 0.85
	roadMinLine  = 2000.0
	roadKeep     = 500.0 // metres around the line whose roads are kept
)

// open: the line doesn't come back to its start.
func (ln geoLine) open() bool {
	n := len(ln.x) - 1
	return n > 0 && math.Hypot(ln.x[0]-ln.x[n], ln.z[0]-ln.z[n]) > geoMaxGap
}

// extent is the longer side of the line's box.
func (ln geoLine) extent() float64 {
	x0, x1, z0, z1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range ln.x {
		x0, x1, z0, z1 = min(x0, ln.x[i]), max(x1, ln.x[i]), min(z0, ln.z[i]), max(z1, ln.z[i])
	}
	return max(x1-x0, z1-z0)
}

// tryRoads places a track on the roads around a place. Only the exact car position is good enough.
func (l *Library) tryRoads(gameID, track string, p maps3d.Place, lines []geoLine, from string) (bool, error) {
	var ln geoLine
	for _, x := range lines {
		if x.exact && x.length() >= roadMinLine {
			ln = x
			break
		}
	}
	if ln.x == nil {
		return false, nil
	}
	if l.Live() == game.LiveDriving { // the search uses most of the processor for some seconds
		return false, &NotPlacedError{"This track is placed on the map when you are not driving."}
	}
	g, err := l.Maps.Roads(p, min(12000, ln.extent()+3000))
	if err != nil {
		return false, err
	}
	s, ok := telemetry.FitToRoads(g, ln.x, ln.z, true)
	log.Printf("3D: %s on the roads around %.4f,%.4f: %.1f %% of the line within 15 m and %.1f %% within 5 m (the next best place %.1f and %.1f %%), %.1f m off", track, p.Lat, p.Lon, s.Coverage*100, s.Tight*100, s.Next*100, s.NextTight*100, s.Fit.RMS)
	if !ok || !s.Sure() {
		return false, nil
	}
	if math.Abs(s.Fit.Scale-1) > 0.002 {
		return false, nil
	}
	fit := s.Fit
	l.dropGeo(gameID, track)
	return true, l.keepGeo(gameID, track, keptGeo{Geo: near(g, fit, ln), From: from, Fit: &fit})
}

// near keeps the roads close to the placed line.
func near(g telemetry.GeoTrack, f telemetry.GeoFit, ln geoLine) telemetry.GeoTrack {
	cells := map[[2]int]bool{}
	for i := range ln.x {
		e, n := f.Apply(ln.x[i], ln.z[i])
		for a := -1; a <= 1; a++ {
			for b := -1; b <= 1; b++ {
				cells[[2]int{int(math.Floor(e/roadKeep)) + a, int(math.Floor(n/roadKeep)) + b}] = true
			}
		}
	}
	out := telemetry.GeoTrack{Lat: g.Lat, Lon: g.Lon}
	for _, w := range g.Ways {
		var cur []float32
		for i := 0; i+1 < len(w); i += 2 {
			if cells[[2]int{int(math.Floor(float64(w[i]) / roadKeep)), int(math.Floor(float64(w[i+1]) / roadKeep))}] {
				cur = append(cur, w[i], w[i+1])
				continue
			}
			if len(cur) >= 4 {
				out.Ways = append(out.Ways, cur)
			}
			cur = nil
		}
		if len(cur) >= 4 {
			out.Ways = append(out.Ways, cur)
		}
	}
	return out
}

// roadFit is the placement of a track on ordinary roads (nil: it lies on race track lines).
func (l *Library) roadFit(gameID, track string) *telemetry.GeoFit {
	return l.keptGeoOf(gameID, track).Fit
}

// stageHints: stages whose name OpenStreetMap's search doesn't know as a place.
var stageHints = map[string]string{"hafren": "52.475, -3.66", "livigno": "46.538, 10.135"}

// tryNames looks a track up by names and tries the roads there: several places can have the same name (Munster is
// also a village 100 km from the Munster of the rally), so up to five are tried.
func (l *Library) tryNames(gameID, track string, names []string, lines []geoLine) (bool, error) {
	tried, seen := 0, []maps3d.Place(nil)
	for word, where := range stageHints { // a hint where to look; whether it is right, the driven line decides
		if p, ok := readPlace(where); ok && strings.Contains(strings.ToLower(track), word) {
			tried++
			seen = append(seen, p)
			if done, err := l.tryRoads(gameID, track, p, lines, "its name"); done || err != nil {
				return done, err
			}
		}
	}
	for _, q := range names {
		ps, err := l.Maps.Search(q)
		if err != nil {
			return false, err
		}
		for _, p := range ps {
			if tried == 5 {
				return false, nil
			}
			if !far(p, seen) {
				continue
			}
			tried++
			seen = append(seen, p)
			if done, err := l.tryRoads(gameID, track, p, lines, "its name: "+q); done || err != nil {
				return done, err
			}
		}
	}
	return false, nil
}

// findStage looks a rally stage up: first where the other stages of the same rally lie, then by its name.
func (l *Library) findStage(gameID, track, name string, lines []geoLine) error {
	for _, s := range l.siblingPlaces(gameID, track, lines) {
		if done, err := l.tryRoads(gameID, track, s.place, lines, "the map of "+s.track); done || err != nil {
			return geoErr(err)
		}
	}
	if done, err := l.tryNames(gameID, track, stageNames(name), lines); done || err != nil {
		return geoErr(err)
	}
	msg := "SetupMan could not place this stage by its name. Enter its location: a village or coordinates within a few kilometres of it."
	c := &l.scene3D
	c.mu.Lock()
	if c.notFound == nil {
		c.notFound = map[string]string{}
	}
	c.notFound[gameID+"/"+track] = msg
	c.mu.Unlock()
	return &NotPlacedError{msg}
}

// sibling is where another stage of the same rally puts this one.
type sibling struct {
	track string
	place maps3d.Place
}

// siblingPlaces: a game builds the stages of one rally on one map, so the placement of a stage already found puts
// the others of that rally (the same first word) where they really are, by its turn and shift alone. Alsace Sommet
// is Petit Ballon driven the other way, and "Sommet" is no place name (rig test 2026-12-08, D-312). Whether a place
// is right, the roads there decide (tryRoads).
func (l *Library) siblingPlaces(gameID, track string, lines []geoLine) []sibling {
	var ln geoLine
	for _, x := range lines {
		if x.exact {
			ln = x
			break
		}
	}
	rally := firstWord(track)
	if ln.x == nil || rally == "" || l.db == nil {
		return nil
	}
	prefix := geoKV(gameID, "")
	kv, err := l.db.KVPrefix(prefix)
	if err != nil {
		return nil
	}
	var out []sibling
	for key, v := range kv {
		other := strings.TrimPrefix(key, prefix)
		if other == strings.ToLower(track) || firstWord(other) != rally || v == "" {
			continue
		}
		var k keptGeo
		if json.Unmarshal([]byte(v), &k) != nil || k.Fit == nil || k.V < 2 {
			continue
		}
		out = append(out, sibling{other, siblingPlace(k, ln)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].track < out[j].track })
	return out
}

// siblingPlace is where another stage's placement puts the middle of a line.
func siblingPlace(k keptGeo, ln geoLine) maps3d.Place {
	x0, x1, z0, z1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range ln.x {
		x0, x1, z0, z1 = min(x0, ln.x[i]), max(x1, ln.x[i]), min(z0, ln.z[i]), max(z1, ln.z[i])
	}
	e, n := k.Fit.Apply((x0+x1)/2, (z0+z1)/2)
	lat, lon := k.Geo.LatLon(e, n)
	return maps3d.Place{Lat: lat, Lon: lon}
}

func firstWord(s string) string {
	if w := strings.Fields(strings.ToLower(s)); len(w) > 1 {
		return w[0]
	}
	return ""
}

// far: not close to a place that was tried already.
func far(p maps3d.Place, seen []maps3d.Place) bool {
	for _, s := range seen {
		g := telemetry.GeoTrack{Lat: s.Lat, Lon: s.Lon}
		if math.Abs(s.Lat-p.Lat) < 1 && math.Abs(s.Lon-p.Lon) < 1 {
			if e, n := g.EN(p.Lat, p.Lon); math.Hypot(e, n) < 4000 {
				return false
			}
		}
	}
	return true
}

// stageNames are the names to look a stage up by, the most precise first: "Sweden Ransbysätter East" is the rally, the
// place and which part of it. Which words are the place isn't known ("Monte-Carlo La Bollène-Vésubie Col De Turini",
// "Wales Hafren North"), so words are left out from the end and from the front.
func stageNames(name string) []string {
	w := strings.Fields(strings.ReplaceAll(name, "_", " "))
	if len(w) < 2 {
		return w
	}
	rally, place := w[0], w[1:]
	var out []string
	add := func(words []string, suffix string) {
		if len(out) == maxNames || len(words) == 1 && len([]rune(words[0])) < 4 {
			return
		}
		q := strings.Join(words, " ") + suffix
		for _, o := range out {
			if o == q {
				return
			}
		}
		out = append(out, q)
	}
	n := len(place)
	add(place, ", "+rally)
	if n > 1 {
		add(place[:n-1], ", "+rally)
	}
	add(place[:1], " forest, "+rally) // many gravel stages are named after their forest
	for k := 1; k < n; k++ {
		add(place[:n-k], "")
		add(place[k:], "")
	}
	add(place, "")
	add(w, "")
	return out
}

// maxNames: a search takes a second.
const maxNames = 10
