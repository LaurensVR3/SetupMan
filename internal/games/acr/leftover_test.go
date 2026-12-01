package acr

import (
	"testing"
	"time"
)

// Another game's data stays in the shared pages after it closed: it must not become an AC Rally session.
func TestLeftoverPages(t *testing.T) {
	var l leftover
	a, b := time.Unix(1000, 0), time.Unix(2000, 0)
	for i := 0; i < 5; i++ {
		if !l.is(a, 777) {
			t.Fatal("stale data was taken")
		}
	}
	if l.is(a, 778) || l.is(a, 778) {
		t.Error("the game's own data was refused") // also while it pauses afterwards
	}
	if !l.is(b, 778) {
		t.Error("the game was started again: its old data was taken")
	}
	if l.is(b, 779) {
		t.Error("new data was refused")
	}
}
