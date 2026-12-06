package maps3d

import "testing"

// Race tracks come first and are counted, whatever Nominatim's order.
func TestReadSearchRaceFirst(t *testing.T) {
	b := []byte(`[{"lat":"50.73","lon":"12.47","type":"industrial","display_name":"Sachsenring, Zwickau"},
		{"lat":"50.79","lon":"12.69","type":"sports_centre","display_name":"Sachsenring Hohenstein Ernstthal"}]`)
	ps, n, err := readSearch(b)
	if err != nil || n != 1 || len(ps) != 2 || ps[0].Lat != 50.79 {
		t.Errorf("%v %d %v", ps, n, err)
	}
}
