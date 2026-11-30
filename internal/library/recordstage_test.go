package library

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"setupman/internal/game"
	"setupman/internal/telemetry"
)

// stageGame plays rally stages in real time (D-228): one that is finished after 2.5 s, one that is given up, and
// one that is finished after 2.2 s.
type stageGame struct {
	fakeGame
	mu    sync.Mutex
	start time.Time
}

func (g *stageGame) RecordChannels() []game.ExtraChannel {
	return []game.ExtraChannel{{Name: "TIME", Unit: "s"}, {Name: "_LAPS"}, {Name: "_LAST_LAP", Unit: "ms"}, {Name: "_RUN"}, {Name: "SPEED", Unit: "m/s"}}
}
func (g *stageGame) OpenRecord() (game.ExtraReader, error) { return g, nil }
func (g *stageGame) Close()                                {}
func (g *stageGame) Telemetry() (game.Telemetry, bool) {
	return game.Telemetry{Live: true, Stage: true, Car: "MyRally2", Track: "Munster", Session: "stage"}, true
}

func (g *stageGame) Read(dst []float32) (live, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.start.IsZero() {
		g.start = time.Now()
	}
	t := time.Since(g.start).Seconds()
	dst[4] = 50
	set := func(clock float64, laps, last, run int) {
		dst[0], dst[1], dst[2], dst[3] = float32(clock), float32(laps), float32(last), float32(run)
	}
	switch {
	case t < 0.5:
		set(0, 0, 0, 0)
		return false, true
	case t < 3.0:
		set(t-0.5, 0, 0, 0)
	case t < 3.04: // over the line: the count follows a moment later
		set(t-3.0, 0, 0, 0)
	case t < 3.8:
		set(t-3.0, 1, 2500, 0)
	case t < 4.2:
		set(0, 1, 2500, 1)
		return false, true
	case t < 5.2: // given up after a second
		set(t-4.2, 1, 2500, 1)
	case t < 5.6:
		set(0, 1, 2500, 2)
		return false, true
	case t < 7.8:
		set(t-5.6, 1, 2500, 2)
	case t < 7.84:
		set(t-7.8, 1, 2500, 2)
	case t < 8.6:
		set(t-7.8, 2, 2200, 2)
	default:
		set(0, 2, 2200, 3)
		return false, true
	}
	return true, true
}

// Every finished stage becomes a file of its own with one full lap of exactly its time.
func TestRecordStages(t *testing.T) {
	g := &stageGame{}
	l, _ := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	l.TelemetryDir = t.TempDir()
	l.startExtra(g, 9)
	time.Sleep(9 * time.Second)
	l.stopExtra("acc")
	l.tele().extraWG.Wait()
	dir := l.recordFolder("acc")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var times []int
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".ld") {
			continue
		}
		f, laps, err := telemetry.IndexFile(dir, e.Name(), "acr")
		if err != nil {
			t.Fatal(err)
		}
		full := 0
		for _, lap := range laps {
			if lap.Complete {
				full++
				times = append(times, lap.LapMs)
				if lap.DistM < 90 || lap.DistM > 140 {
					t.Errorf("%s: %.0f m", e.Name(), lap.DistM)
				}
			}
		}
		if full != 1 || f.Track != "munster" || f.Car != "MyRally2" {
			t.Errorf("%s: %d full laps, %s %s", e.Name(), full, f.Track, f.Car)
		}
	}
	if len(times) != 2 || times[0]+times[1] != 4700 || (times[0] != 2500 && times[0] != 2200) {
		t.Errorf("stage times %v", times)
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) > 0 {
		t.Error(parts)
	}
}
