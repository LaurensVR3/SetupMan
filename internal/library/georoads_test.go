package library

import (
	"math"
	"strings"
	"testing"

	"setupman/internal/game"
	"setupman/internal/telemetry"
)

func TestStageNames(t *testing.T) {
	for name, want := range map[string][]string{
		"Sweden Ransbysätter East": {"Ransbysätter East, Sweden", "Ransbysätter, Sweden", "Ransbysätter forest, Sweden"},
		"Wales Hafren North":       {"Hafren North, Wales", "Hafren, Wales", "Hafren forest, Wales"},
		"Monte-Carlo Sisteron":     {"Sisteron, Monte-Carlo", "Sisteron forest, Monte-Carlo", "Sisteron"},
		"Livigno":                  {"Livigno"},
	} {
		got := stageNames(name)
		if len(got) > maxNames || len(got) < len(want) {
			t.Errorf("%s: %q", name, got)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: %q, want %q", name, got[i], want[i])
			}
		}
	}
	turini := strings.Join(stageNames("Monte-Carlo La Bollène-Vésubie Col De Turini"), "|")
	for _, q := range []string{"|Col De Turini", "|La Bollène-Vésubie|"} {
		if !strings.Contains(turini+"|", q) {
			t.Error(turini)
		}
	}
}

func TestNearKeepsOnlyRoadsAroundTheLine(t *testing.T) {
	ln := geoLine{x: []float64{0, 500, 1000}, z: []float64{0, 0, 0}, exact: true}
	g := telemetry.GeoTrack{Ways: [][]float32{{0, 10, 900, 10}, {20000, 0, 21000, 0}}}
	out := near(g, telemetry.GeoFit{Scale: 1}, ln)
	if len(out.Ways) != 1 || out.Ways[0][1] != 10 {
		t.Errorf("%v", out.Ways)
	}
	if !ln.open() || ln.extent() != 1000 {
		t.Error(ln.open(), ln.extent())
	}
}

// Alsace Sommet is Petit Ballon driven the other way: Petit Ballon's placement puts Sommet's line on the right
// roads, in the Vosges, while "Sommet" finds no such place by name (rig test 2026-12-08, D-312).
func TestSiblingStagePlace(t *testing.T) {
	g := &fakeGame{installed: true, folder: setupFolder(t), live: game.LiveUnknown}
	l, _ := newLib(t, g)
	pb := keptGeo{Geo: telemetry.GeoTrack{Lat: 47.9806263, Lon: 7.12603}, From: "its name: petit ballon, alsace", V: 2,
		Fit: &telemetry.GeoFit{Mirror: true, Angle: 1.5188999203149756, Scale: 1.0014658254114674, E: -394.8744967325935, N: 5720.499753862836}}
	if err := l.keepGeo("acr", "alsace petit ballon", pb); err != nil {
		t.Fatal(err)
	}
	other := pb
	other.Fit = &telemetry.GeoFit{Mirror: true, Angle: 1, Scale: 1}
	l.keepGeo("acr", "sweden ransbysätter east", other) // another rally: not a sibling
	l.keepGeo("ac", "alsace petit ballon", other)       // another game: not a sibling
	ln := geoLine{x: []float64{-5896, -4000, -2571}, z: []float64{-1205, 0, 1207}, exact: true}
	got := l.siblingPlaces("acr", "Alsace Sommet", []geoLine{ln})
	if len(got) != 1 || got[0].track != "alsace petit ballon" {
		t.Fatalf("siblings %+v", got)
	}
	if p := got[0].place; math.Abs(p.Lat-47.99399) > 0.0005 || math.Abs(p.Lon-7.11781) > 0.0005 {
		t.Errorf("placed at %.5f, %.5f, want about 47.99399, 7.11781", p.Lat, p.Lon)
	}
	if s := l.siblingPlaces("acr", "alsace petit ballon", []geoLine{ln}); len(s) != 0 {
		t.Errorf("a stage is its own sibling: %+v", s)
	}
}
