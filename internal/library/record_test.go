package library

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/motec"
	"setupman/internal/telemetry"
)

// recGame is a fake game whose telemetry SetupMan records itself (D-204): laps of 1.237 s on a
// clock that runs with real time, the exact lap time reported a few readings after each crossing.
type recGame struct {
	fakeGame
	mu    sync.Mutex
	start time.Time
	reads int
}

func (g *recGame) RecordChannels() []game.ExtraChannel {
	return []game.ExtraChannel{{Name: "TIME", Unit: "s"}, {Name: "_LAPS"}, {Name: "_LAST_LAP", Unit: "ms"}, {Name: "SPEED", Unit: "m/s"}}
}
func (g *recGame) OpenRecord() (game.ExtraReader, error) { return &recFake{g: g}, nil }
func (g *recGame) Telemetry() (game.Telemetry, bool) {
	return game.Telemetry{Live: true, Car: "my-car", Track: "test_track", Session: "practice"}, true
}

const recLapMs = 1237

type recFake struct{ g *recGame }

func (r *recFake) Read(dst []float32) (bool, bool) {
	r.g.mu.Lock()
	defer r.g.mu.Unlock()
	if r.g.start.IsZero() {
		r.g.start = time.Now()
	}
	r.g.reads++
	// paused from 1.5 to 2.0 s: the lap clock stops
	wall := time.Since(r.g.start).Milliseconds()
	live := wall < 1500 || wall >= 2000
	ms := wall - min(max(wall-1500, 0), 500) + 400 // the out-lap: 837 ms
	laps := ms / recLapMs
	dst[0] = float32(ms%recLapMs) / 1000
	// the game reports the lap 60 ms after the crossing
	if ms%recLapMs < 60 && laps > 0 {
		laps--
	}
	dst[1] = float32(laps)
	dst[2] = 0
	if laps > 0 {
		dst[2] = recLapMs
	}
	dst[3] = 50
	return live, true
}
func (r *recFake) Close() {}

func TestRecordTelemetry(t *testing.T) {
	g := &recGame{}
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	l.TelemetryDir = t.TempDir()
	l.startExtra(g, 9)
	time.Sleep(4700 * time.Millisecond) // three laps, a pause and a bit
	l.stopExtra("acc")
	l.tele().extraWG.Wait()

	dir := l.recordFolder("acc")
	files, _ := filepath.Glob(filepath.Join(dir, "*.ld"))
	if len(files) != 1 {
		t.Fatalf("one file expected (each save replaces the one before): %v", files)
	}
	name := filepath.Base(files[0])
	track, car, _, ok := telemetry.ParseName(name)
	if !ok || track != "test_track" || car != "my-car" || !strings.HasPrefix(name, "test_track-my~car-") {
		t.Fatalf("name %q: %q %q %v", name, track, car, ok)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(m) != 0 {
		t.Errorf("unfinished saves left behind: %v", m)
	}
	lf, err := motec.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if _, ok := lf.Channel("_LAPS"); ok || len(lf.Channels) != 2 {
		t.Fatalf("channels: %+v", lf.Channels)
	}
	laps, err := lf.Laps()
	if err != nil {
		t.Fatal(err)
	}
	full := 0
	for _, lap := range laps {
		if lap.Complete {
			full++
			if math.Abs(lap.Time*1000-recLapMs) > 1 {
				t.Errorf("lap %d: %.4f s, want the game's %d ms", lap.N, lap.Time, recLapMs)
			}
		}
	}
	if d := lf.Duration(); d < 4.5 {
		t.Errorf("the pause should stay in the file's time: %.2f s", d)
	}
	if full < 2 {
		t.Fatalf("at least 2 full laps expected: %+v", laps)
	}
	if _, err := os.Stat(strings.TrimSuffix(files[0], ".ld") + ".ldx"); err != nil {
		t.Errorf("lap markers: %v", err)
	}
}

// All saves of a long recording together stay a small multiple of the final file (review 2026-11-30).
func TestSaveDue(t *testing.T) {
	const lap = 105 * recordHz
	written, saved, saves := 0, 0, 0
	final := 24 * 3600 * recordHz
	for n := lap; n <= final; n += lap {
		if saveDue(n, saved, true) {
			written, saved, saves = written+n, n, saves+1
		}
	}
	if written > 6*final || saves < 10 {
		t.Errorf("%d saves wrote %.1f times the final file", saves, float64(written)/float64(final))
	}
	if !saveDue(1000, 0, true) || !saveDue(1001, 1000, false) || saveDue(1100, 1000, true) {
		t.Error("first lap, in the pits, on track")
	}
}
