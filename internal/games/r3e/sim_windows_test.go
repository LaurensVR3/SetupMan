package r3e

import (
	"encoding/binary"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"setupman/internal/games/gamekit"
)

// TestSimulate plays RaceRoom's live data for a few minutes, to check SetupMan end to end on a PC without the game.
// Only with SETUPMAN_SIM=<seconds>; build it as RRRE64.exe (go test -c -o RRRE64.exe) so SetupMan sees "the game".
func TestSimulate(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("SETUPMAN_SIM"))
	if secs <= 0 {
		t.Skip("set SETUPMAN_SIM")
	}
	b := fakeBlock()
	write, done, err := gamekit.FakeShared(mapName, b)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	put := func(name string, v int32) { binary.LittleEndian.PutUint32(b[s(name):], uint32(v)) }
	putF := func(o int, v float64) { binary.LittleEndian.PutUint32(b[o:], math.Float32bits(float32(v))) }
	putD := func(o int, v float64) { binary.LittleEndian.PutUint64(b[o:], math.Float64bits(v)) }
	const lap = 40.0 // seconds per lap
	start := time.Now()
	fuel := 60.0
	for time.Since(start) < time.Duration(secs)*time.Second {
		el := time.Since(start).Seconds()
		laps := int(el / lap)
		frac := math.Mod(el, lap) / lap
		put("completed_laps", int32(laps))
		put("current_lap_valid", 1)
		if laps > 0 {
			putF(s("lap_time_previous_self"), lap) // exactly the lap clock, as the game
		} else {
			putF(s("lap_time_previous_self"), -1)
		}
		putF(s("lap_time_current_self"), math.Mod(el, lap))
		putF(s("lap_distance_fraction"), frac)
		fuel -= 0.05 * 2.5 / lap
		putF(s("fuel_left"), fuel)
		putF(s("session_time_remaining"), 1800-el)
		putD(p("game_simulation_time"), 100+el)
		a := frac * 2 * math.Pi
		putD(p("position"), 300*math.Cos(a))
		putD(p("position")+16, 300*math.Sin(a))
		speed := 50 + 10*math.Sin(4*a)
		putF(s("car_speed"), speed)
		putF(s("throttle"), 0.8)
		write(b)
		time.Sleep(10 * time.Millisecond) // the game writes far more often than SetupMan reads
	}
}
