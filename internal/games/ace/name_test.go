package ace

import (
	"testing"

	"setupman/internal/game"
)

func TestGameName(t *testing.T) {
	for in, want := range map[string]string{
		"ABC R 2630 0.9.1 base": "ABC R 2630 0-9-1 base", "E. Smith 15C+": "E Smith 15C+", "plain": "plain", "...": "Setup",
	} {
		if game.SafeName(New(), "") != "" {
			t.Error("an empty name became a name")
		}
		if got := New().GameName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
