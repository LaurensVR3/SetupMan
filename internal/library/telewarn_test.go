package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"setupman/internal/game"
)

// Telemetry laps 0 in the setup driven is reported while recording (D-206), also when SetupMan
// isn't sure which setup it is but every likely one has 0; it goes away once the file has laps.
func TestNoTelemetryWarning(t *testing.T) {
	folder := setupFolder(t) // telemetry laps 0 in every setup
	g := &fakeGame{installed: true, folder: folder, live: game.LiveUnknown}
	l, _ := newLib(t, g)
	l.Apply()
	td, _ := l.Track("acc", "ferrari_296_gt3", "spa")
	drive := func(inPit bool) {
		l.feedTelemetry(g, game.Telemetry{Live: true, Session: "practice", Car: "ferrari_296_gt3", Track: "Spa", InPit: inPit,
			PitLaneKnown: true, InPitLane: inPit, Fuel: 30, TC: 4, ABS: 3, Map: 1}, true)
	}
	setLaps := func(name, from, to string) {
		p := filepath.Join(folder, "ferrari_296_gt3", "Spa", name)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.Replace(string(b), `"telemetryLaps": `+from, `"telemetryLaps": `+to, 1)
		if s == string(b) {
			t.Fatal("telemetry laps not found in the test file")
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	drive(true)
	drive(false) // a and b are equally likely, both have 0
	if rec := l.Recording(); rec.SetupID != 0 || !rec.NoTelemetry {
		t.Fatalf("both likely setups have 0, expected the warning: %+v", rec)
	}
	setLaps("a.json", "0", "99")
	drive(true)
	drive(false)
	if l.Recording().NoTelemetry {
		t.Error("one likely setup has telemetry laps: no warning")
	}
	var a, b int64
	for _, id := range td.SetupIDs {
		if s, _ := l.db.Setup(id); s.Name == "a" {
			a = id
		} else {
			b = id
		}
	}
	if err := l.SetRecordingSetup(b); err != nil {
		t.Fatal(err)
	}
	if !l.Recording().NoTelemetry {
		t.Error("b has 0: expected the warning after choosing it")
	}
	if err := l.SetRecordingSetup(a); err != nil {
		t.Fatal(err)
	}
	if l.Recording().NoTelemetry {
		t.Error("a has 99: no warning after choosing it")
	}
}
