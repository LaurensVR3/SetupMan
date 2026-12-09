package lmu

import (
	"fmt"
	"unicode/utf8"
)

// Guarding against a changed layout (code review 2026-12-06, D-279). SetupMan reads LMU's block at fixed
// places (layout.go). A game update that adds or moves a field would make it read the wrong numbers without
// any sign, so every read first checks that the parts it uses still agree with each other. The block holds
// the same facts in several places: the player's id and car name in both the telemetry and the scoring, the
// track name in both the telemetry and the session info. A field added before one of them shifts it, and
// they no longer agree. Text fields near the end of each part must still be readable text.

// checkedVersions are the game versions whose layout was checked against the official header and a real
// block (D-266). Another version is used too, as long as the checks below pass; it is only logged.
var checkedVersions = map[int]bool{14200: true, 15000: true} // 15000 = v1.5: only a car class added to an enum SetupMan does not read (D-320)

// layoutFits checks one copy of the player's telemetry, the session info and the player's scoring
// (each starting at its own struct). sc may be nil when the player has no scoring entry yet.
func layoutFits(tel, info, sc []byte) error {
	if len(tel) < telemT.size || len(info) < scoringInfoT.size || (sc != nil && len(sc) < vehScoringT.size) {
		return fmt.Errorf("a part of the block is too short")
	}
	tt := func(name string, n int) (string, bool) { return cText(tel, telemT.offset[name], n) }
	track, ok1 := tt("mTrackName", 64)
	model, ok2 := tt("mVehicleModel", 30)
	infoTrack, ok3 := cText(info, scoringInfoT.offset["mTrackName"], 64)
	if !ok1 || !ok2 || !ok3 {
		return fmt.Errorf("names are not readable text (track %q, car %q, session track %q)", track, model, infoTrack)
	}
	if track != infoTrack {
		return fmt.Errorf("track %q in the telemetry, %q in the session info", track, infoTrack)
	}
	if sc == nil {
		return nil
	}
	name, ok1 := tt("mVehicleName", 64)
	scName, ok2 := cText(sc, vehScoringT.offset["mVehicleName"], 64)
	file, ok3 := cText(sc, vehScoringT.offset["mVehFilename"], 32)
	if !ok1 || !ok2 || !ok3 {
		return fmt.Errorf("car names are not readable text (%q, %q, %q)", name, scName, file)
	}
	if name != scName || le32(tel, telemT.offset["mID"]) != le32(sc, vehScoringT.offset["mID"]) {
		return fmt.Errorf("the player's car is %q (id %d) in the telemetry, %q (id %d) in the scoring",
			name, le32(tel, telemT.offset["mID"]), scName, le32(sc, vehScoringT.offset["mID"]))
	}
	return nil
}

// cText reads a zero-terminated text field; false when it holds no readable text (control characters
// or broken UTF-8 before the end), as when the field's place has moved.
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
