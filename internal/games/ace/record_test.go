package ace

import (
	"encoding/binary"
	"math"
	"testing"
)

// SetupMan's own recording of AC EVO (D-328): ACC's channel names and units, the lap clock in seconds.
func TestRecord(t *testing.T) {
	g := &Game{}
	chans := g.RecordChannels()
	seen := map[string]bool{}
	for _, c := range chans {
		if seen[c.Name] {
			t.Errorf("%s twice", c.Name)
		}
		seen[c.Name] = true
	}
	for _, n := range []string{"TIME", "_LAPS", "_LAST_LAP", "SPEED", "GEAR", "TYRE_PRESS_LF", "TYRE_PRESS_RR"} {
		if !seen[n] {
			t.Errorf("no %s", n)
		}
	}
	ph, gr := make([]byte, extraPhysics), make([]byte, extraGraphics)
	le := binary.LittleEndian
	le.PutUint32(gr[gStatus:], 2)
	le.PutUint32(gr[gCurrentMs:], 61_500)
	le.PutUint32(gr[gLaps:], 4)
	le.PutUint32(gr[gLastMs:], 98_765)
	le.PutUint32(ph[pSpeed:], math.Float32bits(180))
	le.PutUint32(ph[16:], 3) // 2nd gear
	le.PutUint32(ph[pPress+12:], math.Float32bits(27.5))
	dst := make([]float32, len(chans))
	if !parseRecord(ph, gr, dst) {
		t.Fatal("not live")
	}
	got := map[string]float32{}
	for i, c := range chans {
		got[c.Name] = dst[i]
	}
	if got["TIME"] != 61.5 || got["_LAPS"] != 4 || got["_LAST_LAP"] != 98_765 || math.Abs(float64(got["SPEED"])-50) > 0.001 || got["GEAR"] != 2 || got["TYRE_PRESS_RR"] != 27.5 {
		t.Errorf("values: %v", got)
	}
	le.PutUint32(gr[gStatus:], 1) // replay or menu
	if parseRecord(ph, gr, dst) || parseRecord(nil, nil, dst) {
		t.Error("live outside a session")
	}
}
