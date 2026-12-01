package library

import (
	"strings"
	"testing"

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
