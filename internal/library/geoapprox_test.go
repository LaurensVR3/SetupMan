package library

import "testing"

// Issue #16 (D-330): a mod a little larger than the real track is placed (scaled); one that is really off is placed
// as well as possible, with how far off it is; a track that hardly touches the lines is not placed at all.
func TestPlaceTrackBestEffort(t *testing.T) {
	g, lap := loop(0.3, 0.2, true)
	if scaled, ok, _ := placeTrack(g, []geoLine{lap}); !ok || scaled {
		t.Errorf("exact: scaled %v ok %v", scaled, ok)
	}
	big := geoLine{exact: true}
	for i := range lap.x { // 2 % larger, around its middle
		big.x, big.z = append(big.x, 120+(lap.x[i]-120)*1.02), append(big.z, 340+(lap.z[i]-340)*1.02)
	}
	if placesTrack(g, []geoLine{big}) {
		t.Log("2 % larger fits without scaling as well")
	}
	if scaled, ok, _ := placeTrack(g, []geoLine{big}); !ok {
		t.Errorf("2 %% larger: scaled %v ok %v", scaled, ok)
	}
	// a changed layout: one side of the lap moved out by 40 m
	moved := geoLine{exact: true}
	for i := range lap.x {
		x, z := lap.x[i], lap.z[i]
		if i > 100 && i < 220 {
			x += 40
		}
		moved.x, moved.z = append(moved.x, x), append(moved.z, z)
	}
	scaled, ok, approx := placeTrack(g, []geoLine{moved})
	if ok || approx == nil || approx.Coverage < geoApproxMin || approx.Coverage >= geoCoverage || approx.Farthest < 30 || approx.Farthest > 50 {
		t.Fatalf("changed layout: scaled %v ok %v approx %+v", scaled, ok, approx)
	}
	// mirrored: not even a best effort
	_, flipped := loop(0.3, 0.2, false)
	if _, ok, approx := placeTrack(g, []geoLine{flipped}); ok || approx != nil {
		t.Errorf("mirrored: ok %v approx %+v", ok, approx)
	}
}
