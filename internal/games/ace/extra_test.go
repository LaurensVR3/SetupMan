package ace

import (
	"encoding/binary"
	"math"
	"testing"
)

// The player's car is found by its id, wherever the id table starts.
func TestExtra(t *testing.T) {
	for _, base := range []int{gCarIDs, gCarIDs + 4} {
		ph, gr := make([]byte, extraPhysics), make([]byte, extraGraphics+4)
		binary.LittleEndian.PutUint32(gr[gStatus:], 2)
		binary.LittleEndian.PutUint32(gr[gLaps:], 3)
		gr[gValid], gr[gActive] = 1, 20
		binary.LittleEndian.PutUint64(gr[gPlayerID:], 0x1122334455667788)
		binary.LittleEndian.PutUint64(gr[gPlayerID+8:], 7)
		for i := 0; i < 20; i++ {
			binary.LittleEndian.PutUint64(gr[base+16*i:], uint64(1000+i))
			binary.LittleEndian.PutUint64(gr[base+16*i+8:], 7)
		}
		binary.LittleEndian.PutUint64(gr[base+16*5:], 0x1122334455667788)
		for k, v := range []float32{11, 22, 33} {
			binary.LittleEndian.PutUint32(gr[gCoords+12*5+4*k:], math.Float32bits(v))
		}
		dst := make([]float32, len(extraFields))
		if !parseExtra(ph, gr, dst) {
			t.Fatal("not live")
		}
		n := len(dst)
		if dst[0] != 3 || dst[n-3] != 11 || dst[n-2] != 22 || dst[n-1] != 33 {
			t.Errorf("table at %d: %v %v", base, dst[:6], dst[n-3:])
		}
		binary.LittleEndian.PutUint64(gr[gPlayerID:], 5) // not among the cars: no position, rather than another car's
		parseExtra(ph, gr, dst)
		if dst[n-3] != 0 {
			t.Error("another car's position")
		}
	}
	if parseExtra(nil, nil, nil) {
		t.Error("no pages")
	}
}
