package ace

import (
	"testing"
	"time"
)

func TestParseTelemetryName(t *testing.T) {
	g := New()
	track, car, at, ok := g.ParseTelemetryName("Ferrari 296 GT3/Road AtlantaGP/Ferrari 296 GT3_preset_296gt3_mech_1_Road AtlantaGP_Fri May 15 192509 2026.ld")
	if !ok || track != "road atlantagp" || car != "Ferrari 296 GT3" || !at.Equal(time.Date(2026, 5, 15, 19, 25, 9, 0, standardTime())) {
		t.Errorf("%q %q %v %v", track, car, at, ok)
	}
	if _, _, at, ok := g.ParseTelemetryName("X/Y/X_p_Y_Sat Aug  1 070809 2026.ld"); !ok || at.Day() != 1 {
		t.Errorf("a day of one digit: %v %v", at, ok)
	}
	for _, bad := range []string{"", "a.ld", "X/Y/z.ld", "X/Y/Z/X_p_Y_Sat Aug 01 070809 2026.ld", "X/X_p_Y_Sat Aug 01 070809 2026.ld", "X/Y/X_Sat Foo 01 070809 2026.ld"} {
		if _, _, _, ok := g.ParseTelemetryName(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
	for id, want := range map[string]string{"road atlantagp": "Road Atlanta GP", "red bull ringnational": "Red Bull Ring National", "nurburgring24h": "Nurburgring 24h",
		"watkins glen internationalgp inner loop": "Watkins Glen International GP Inner Loop", "circuit de spa francorchampsgp": "Circuit de Spa Francorchamps GP", "somewhere": "Somewhere"} {
		if got := g.TrackName(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}
