package ams2

import (
	"encoding/binary"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"setupman/internal/games/gamekit"
)

// TestSimulate plays AMS2's live data for a few minutes, to check SetupMan end to end on a PC without the game.
// Only with SETUPMAN_SIM=<seconds>; build it as AMS2AVX.exe (go test -c -o AMS2AVX.exe) so SetupMan sees "the game".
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
	pu := func(o int, v uint32) { binary.LittleEndian.PutUint32(b[o:], v) }
	pf := func(o int, v float64) { binary.LittleEndian.PutUint32(b[o:], math.Float32bits(float32(v))) }
	const lap = 40.0
	pl := oParticipants + participantSize
	start := time.Now()
	seq := uint32(2)
	for time.Since(start) < time.Duration(secs)*time.Second {
		el := time.Since(start).Seconds()
		laps := int(el / lap)
		frac := math.Mod(el, lap) / lap
		pu(oSequence, seq+1) // writing
		pu(pl+pLapsComplete, uint32(laps))
		pf(pl+pLapDistance, frac*3800)
		a := frac * 2 * math.Pi
		pf(pl+pWorldPos, 300*math.Cos(a))
		pf(pl+pWorldPos+8, 300*math.Sin(a))
		if laps > 0 {
			pf(oLastLapTime, lap+float64(laps%3)*0.123)
		} else {
			pf(oLastLapTime, -1)
		}
		pf(oCurrentTime, math.Mod(el, lap))
		pf(oFuelLevel, 0.6-el*0.0005)
		pf(oEventTimeLeft, 1800-el)
		pf(oSpeed, 50+10*math.Sin(4*a))
		pf(oUnfThrottle, 0.8)
		seq += 2
		pu(oSequence, seq) // written
		write(b)
		time.Sleep(50 * time.Millisecond)
	}
}
