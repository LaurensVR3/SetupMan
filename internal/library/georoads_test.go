package library

import (
	"testing"

	"setupman/internal/telemetry"
)

func TestStageNames(t *testing.T) {
	got := stageNames("Sweden Ransbysätter East")
	want := []string{"Ransbysätter East, Sweden", "Ransbysätter, Sweden", "Sweden Ransbysätter East"}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%q, want %q", got[i], want[i])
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
