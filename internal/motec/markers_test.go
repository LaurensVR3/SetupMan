package motec

import "testing"

// Laps from the line crossings in AC EVO's .ldx files.
func TestMarkerLaps(t *testing.T) {
	l := markerLaps([]float64{91.272, 161.442, 230.481}, 235)
	if len(l) != 4 || l[0].Complete || l[3].Complete || !l[1].Complete || l[1].Start != 91.272 || l[1].Time < 70.16 || l[1].Time > 70.18 || l[2].N != 2 {
		t.Errorf("%+v", l)
	}
	if l := markerLaps([]float64{91.272, 161.442, 230.481}, 230.5); len(l) != 3 { // a crossing at the very end of the log
		t.Errorf("a crossing at the end ends no second lap: %+v", l)
	}
	if l := markerLaps([]float64{45.264, 45.264, 45.264, 45.264}, 45.26); l != nil { // standing still
		t.Errorf("%+v", l)
	}
	if l := markerLaps([]float64{50, 50, 50.1, 110, 20}, 200); len(l) != 3 || l[1].Time != 60 {
		t.Errorf("repeated and unordered crossings: %+v", l)
	}
	if markerLaps(nil, 100) != nil {
		t.Error("no crossings, no laps")
	}
}
