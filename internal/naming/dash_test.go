package naming

import "testing"

// A version written with dashes (AC EVO can't load a name with dots, D-231) is read as a version.
func TestDashVersion(t *testing.T) {
	for in, want := range map[string]string{"ABC R 2630 0-9-1 base": "0.9.1", "ABC 0-9": "0.9", "ABC 23-27C": "", "ABC 28-11-26": ""} {
		if got := Parse(in).GameVersion; got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	m := Parse("ABC R 26 base")
	m.Air, m.Track, m.GameVersion = 26, 30, "0.9.1"
	if got := Suggest(m, SessionR, false, "ABC R 26 base"); got != "ABC R 2630 0.9.1 base" {
		t.Error(got)
	}
}
