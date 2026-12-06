package ace

import (
	"fmt"
	"unicode/utf8"
)

// Guarding against a changed layout (code review 2026-12-06, D-279). SetupMan reads AC EVO's pages at fixed
// places (live.go). A game update that adds or moves a field while the pages keep their size would make it
// read plausible but wrong numbers, so a few things that must hold while driving are checked first: the
// status is one SetupMan knows, the car and track names are readable text, the yes/no flags are 0 or 1 and
// the place on the lap lies between 0 and 1. Fields moved by an update fail these almost always.

// pagesFit checks the graphics page and, when given, the static page.
func pagesFit(gr, st []byte) error {
	if len(gr) < graphicsSize || (st != nil && len(st) < staticSize) {
		return fmt.Errorf("a page is too short")
	}
	status := i32(gr, gStatus)
	if status < 0 || status > 3 {
		return fmt.Errorf("status %d", status)
	}
	if status != 2 {
		return nil // menus, replays and pauses hold too little to check
	}
	car, ok := cText(gr, gCarModel, 33)
	if !ok || car == "" {
		return fmt.Errorf("car name %q is not readable text", car)
	}
	if st != nil {
		if track, ok := cText(st, sTrack, 33); !ok || track == "" {
			return fmt.Errorf("track name %q is not readable text", track)
		}
	}
	if v, w := u8(gr, gValid), u8(gr, gPitLane); v > 1 || w > 1 {
		return fmt.Errorf("lap valid %d, pit lane %d: not 0 or 1", v, w)
	}
	if p := f32(gr, gNpos); !(p >= 0 && p <= 1) {
		return fmt.Errorf("place on the lap %v", p)
	}
	return nil
}

// cText reads a zero-terminated text field; false when it holds no readable text.
func cText(b []byte, o, n int) (string, bool) {
	s := b[o : o+n]
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	if !utf8.Valid(s) {
		return "", false
	}
	for _, c := range s {
		if c < 0x20 || c == 0x7f {
			return "", false
		}
	}
	return string(s), true
}
