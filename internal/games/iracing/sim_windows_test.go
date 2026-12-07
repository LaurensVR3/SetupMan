package iracing

import (
	"encoding/binary"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"setupman/internal/games/gamekit"
)

// TestSimulate plays iRacing's live data for a few minutes, to check SetupMan end to end on a PC without the
// simulator. Only with SETUPMAN_SIM=<seconds>; build it as iRacingSim64DX11.exe (go test -c -o …) so SetupMan sees
// "the simulator".
func TestSimulate(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("SETUPMAN_SIM"))
	if secs <= 0 {
		t.Skip("set SETUPMAN_SIM")
	}
	const lap = 40.0
	frame := func(el float64, tick int) []byte {
		laps := int(el / lap)
		last := -1.0
		if laps > 0 {
			last = lap + float64(laps%3)*0.123
		}
		b := fakeBlock(t, map[string]float64{"SessionTime": 100 + el, "IsOnTrack": 1, "LapCompleted": float64(laps),
			"LapLastLapTime": last, "LapCurrentLapTime": math.Mod(el, lap), "FuelLevel": 50 - el*0.05, "AirTemp": 23.9,
			"TrackTempCrew": 38.9, "dcBrakeBias": 56.5, "SessionTimeRemain": 1800 - el, "SessionLapsTotal": 32767,
			"LapDistPct": math.Mod(el, lap) / lap, "Speed": 50, "PitSvFuel": 10, "PitSvLFP": 165.5, "PitSvRFP": 165.5,
			"PitSvLRP": 144.8, "PitSvRRP": 144.8, "dcTractionControl": 4, "PlayerTrackSurface": 3}, sessionSample)
		binary.LittleEndian.PutUint32(b[48:], uint32(tick))
		return b
	}
	write, done, err := gamekit.FakeShared(memMapName, frame(0, 1))
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	start := time.Now()
	for tick := 2; time.Since(start) < time.Duration(secs)*time.Second; tick++ {
		write(frame(time.Since(start).Seconds(), tick))
		time.Sleep(50 * time.Millisecond)
	}
}
