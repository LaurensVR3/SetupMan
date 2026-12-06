package lmu

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

// madeUpBlock is a block with the player's car on track at Spa; its parts agree with each other.
func madeUpBlock() []byte {
	b := make([]byte, mapSize)
	b[offHasVehicle], b[offPlayerIdx] = 1, 0
	binary.LittleEndian.PutUint32(b[offInfo+scoringInfoT.offset["mNumVehicles"]:], 1)
	copy(b[offInfo+scoringInfoT.offset["mTrackName"]:], "Circuit de Spa-Francorchamps")
	tel := offTelem
	copy(b[tel+telemT.offset["mTrackName"]:], "Circuit de Spa-Francorchamps")
	copy(b[tel+telemT.offset["mVehicleName"]:], "Garage 59 2026 #10:LM")
	copy(b[tel+telemT.offset["mVehicleModel"]:], "McLaren 720S LMGT3 Evo")
	binary.LittleEndian.PutUint32(b[tel+telemT.offset["mID"]:], 7)
	sc := offVehScoring
	b[sc+vehScoringT.offset["mIsPlayer"]] = 1
	copy(b[sc+vehScoringT.offset["mVehicleName"]:], "Garage 59 2026 #10:LM")
	copy(b[sc+vehScoringT.offset["mVehFilename"]:], "10_26_GARA16926271")
	binary.LittleEndian.PutUint32(b[sc+vehScoringT.offset["mID"]:], 7)
	return b
}

// A game update that moves fields is noticed: the parts no longer agree (D-279).
func TestLayoutFits(t *testing.T) {
	b := madeUpBlock()
	if err := blockFits(b); err != nil {
		t.Fatalf("matching block refused: %v", err)
	}
	// a field of 8 bytes added at the start of the scoring entries: every scoring field moves
	shifted := madeUpBlock()
	copy(shifted[offVehScoring+8:], b[offVehScoring:offVehScoring+vehScoringT.size])
	clear(shifted[offVehScoring : offVehScoring+8])
	shifted[offVehScoring+vehScoringT.offset["mIsPlayer"]] = 1
	if err := blockFits(shifted); err == nil {
		t.Error("shifted scoring accepted")
	}
	// a field added in the telemetry before the track name
	moved := madeUpBlock()
	copy(moved[offTelem+telemT.offset["mTrackName"]:], "\x01\x02junk")
	if err := blockFits(moved); err == nil || !strings.Contains(err.Error(), "readable") {
		t.Errorf("unreadable track name: %v", err)
	}
	// the menus have no player car: nothing to check
	menu := make([]byte, mapSize)
	if err := blockFits(menu); err != nil {
		t.Errorf("menu: %v", err)
	}
}

// A block that doesn't fit gives its own notice, never the plugins advice.
func TestBrokenLayoutNotice(t *testing.T) {
	g := New()
	g.layoutBroken("test")
	g.lastRead = time.Now()
	if h := g.LiveHint(); !strings.Contains(h, "changed") || strings.Contains(h, "Plugins") {
		t.Errorf("hint %q", h)
	}
}
