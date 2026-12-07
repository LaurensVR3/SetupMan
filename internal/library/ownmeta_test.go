package library

import (
	"testing"

	"setupman/internal/naming"
)

// RaceRoom names start with the car (D-282): initials and temperatures added for a new save are kept.
func TestOwnMeta(t *testing.T) {
	name, own := "audi_r8_lms_race", "race"
	full := naming.Parse(name)
	m := full
	m.Initials, m.Air, m.Track, m.GameVersion = "ABC", 24, 33, "0.9"
	got := ownMeta(m, full, naming.Parse(own))
	if got.Initials != "ABC" || got.Air != 24 || got.Track != 33 || got.GameVersion != "0.9" {
		t.Fatalf("%+v", got)
	}
	sug := naming.Suggest(got, naming.SessionR, false, own)
	again := ownMeta(naming.Parse(sug), naming.Parse(sug), naming.Parse(sug))
	if naming.Suggest(again, naming.SessionR, false, sug) != sug {
		t.Fatalf("name changes again: %q", sug)
	}
	t.Log(sug)
}
