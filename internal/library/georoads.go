package library

// Rally stages and street circuits in 3D (D-238): placed on ordinary roads.

import (
	"log"
	"math"
	"strings"

	"setupman/internal/game"
	"setupman/internal/maps3d"
	"setupman/internal/telemetry"
)

// Measured 2026-12-01 with a driven stage of 12.6 km and every road in 400 km²: the right place covers 99.5 % of
// the line at 2.5 m, the next best place 28 %, the line mirrored (which can't be right) 27.7 %.
const (
	roadCoverage = 0.85
	roadAhead    = 0.20 // how much better than any other place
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
	log.Printf("3D: %s on the roads around %.4f,%.4f: %.1f %% of the line at %.1f m, next best place %.1f %%", track, p.Lat, p.Lon, s.Coverage*100, s.Fit.RMS, s.Next*100)
	if !ok || s.Coverage < roadCoverage || s.Coverage-s.Next < roadAhead {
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

// shippedArea places a stage in an area SetupMan ships; nothing is asked online.
func (l *Library) shippedArea(gameID, track string, lines []geoLine) (bool, error) {
	for _, ln := range lines {
		if !ln.exact || ln.length() < roadMinLine {
			continue
		}
		for _, a := range telemetry.StageAreas(gameID) {
			c := a.Geo.Coverage(a.Fit, ln.x, ln.z, geoLimit)
			log.Printf("3D: %s in the area of %s: %.1f %% of the line on its roads", track, a.Name, c*100)
			if c >= roadCoverage {
				fit := a.Fit
				return true, l.keepGeo(gameID, track, keptGeo{Geo: near(a.Geo, fit, ln), From: "the area of " + a.Name + ", which SetupMan ships", Fit: &fit})
			}
		}
	}
	return false, nil
}

// findStage looks a rally stage up by its name.
func (l *Library) findStage(gameID, track, name string, lines []geoLine) error {
	for _, q := range stageNames(name) {
		ps, err := l.Maps.Search(q)
		if err != nil {
			return geoErr(err)
		}
		if len(ps) == 0 {
			continue
		}
		done, err := l.tryRoads(gameID, track, ps[0], lines, "its name: "+q)
		if done || err != nil {
			return geoErr(err)
		}
		break // one large answer at a time; the user can enter a location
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

// stageNames are the names to look a stage up by: "Sweden Ransbysätter East" is the rally, the place and which part.
func stageNames(name string) []string {
	w := strings.Fields(strings.ReplaceAll(name, "_", " "))
	var out []string
	if len(w) >= 2 {
		rally, place := w[0], w[1:]
		out = append(out, strings.Join(place, " ")+", "+rally)
		if len(place) > 1 {
			out = append(out, strings.Join(place[:len(place)-1], " ")+", "+rally)
		}
	}
	return append(out, strings.Join(w, " "))
}
