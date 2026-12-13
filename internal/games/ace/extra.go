package ace

// SetupMan's extra log for AC EVO (D-229): what its MoTeC files lack. The offsets were checked against the
// header in acevo-shared-memory (MIT, dSyncro), computed apart from SetupMan's own: they are the same.

import (
	"encoding/binary"
	"errors"
	"log"
	"math"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

const (
	extraPhysics  = 756
	extraGraphics = 4900 // up to the cars' ids (60 × 16 bytes); 4904 when the ids start at a multiple of 8

	gPlayerID, gCoords, gActive, gCarIDs = 24, 3124, 3852, 3940
)

type extraField struct {
	name, unit string
	page       byte // 'p' physics, 'g' graphics, 'b' a byte of graphics, 'e' a signed byte of the electronics, 'c' position
	off        int
	isInt      bool
}

var extraFields = func() []extraField {
	f := []extraField{
		{"LAP", "", 'g', gLaps, true},
		{"LAP_TIME", "ms", 'g', gCurrentMs, true},
		{"LAST_LAP", "ms", 'g', gLastMs, true},
		{"LAP_POS", "", 'g', gNpos, false},
		{"LAP_VALID", "", 'b', gValid, true},
		{"PIT_LANE", "", 'b', gPitLane, true},
		{"FUEL", "L", 'g', gFuel, false},
		{"HEADING", "rad", 'p', 208, false},
		{"PITCH", "rad", 'p', 212, false},
		{"ROLL", "rad", 'p', 216, false},
		{"RIDE_HEIGHT_F", "", 'p', 268, false},
		{"RIDE_HEIGHT_R", "", 'p', 272, false},
		{"AIR_TEMP", "°C", 'p', pAir, false},
		{"ROAD_TEMP", "°C", 'p', pRoad, false},
		{"BRAKE_BIAS", "", 'p', pBias, false},
		{"TC_ACTIVE", "", 'p', 204, false},
		{"ABS_ACTIVE", "", 'p', 252, false},
		{"TC_LEVEL", "", 'e', eTC, true},
		{"ABS_LEVEL", "", 'e', eABS, true},
		{"ENGINE_MAP", "", 'e', eMap, true},
	}
	for _, w := range []struct {
		name string
		off  int
	}{{"WHEEL_SLIP", 56}, {"TYRE_WEAR", 120}, {"BRAKE_TEMP", 348}, {"SLIP_RATIO", 640}, {"SLIP_ANGLE", 656}, {"PAD_LIFE", 740}} {
		for i, s := range [4]string{"FL", "FR", "RL", "RR"} {
			f = append(f, extraField{w.name + "_" + s, "", 'p', w.off + 4*i, false})
		}
	}
	return append(f, extraField{"POS_X", "m", 'c', 0, false}, extraField{"POS_Y", "m", 'c', 4, false}, extraField{"POS_Z", "m", 'c', 8, false})
}()

// ExtraChannels lists what the extra log holds for AC EVO.
func (g *Game) ExtraChannels() []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(extraFields))
	for i, f := range extraFields {
		out[i] = game.ExtraChannel{Name: f.name, Unit: f.unit}
	}
	return out
}

// playerCar is the place of the player's car in the positions (-1 = not found). The ids are 16 bytes; the table
// starts at a multiple of 4 or of 8, depending on how the game was built, so the player's own id decides.
func playerCar(gr []byte) int {
	u := func(o int) uint64 { return binary.LittleEndian.Uint64(gr[o:]) }
	a, b := u(gPlayerID), u(gPlayerID+8)
	if a != 0 || b != 0 {
		for _, base := range []int{gCarIDs, gCarIDs + 4} {
			for i := 0; i < 60 && base+16*i+16 <= len(gr); i++ {
				if u(base+16*i) == a && u(base+16*i+8) == b {
					return i
				}
			}
		}
	}
	if u8(gr, gActive) == 1 {
		return 0 // alone on the track
	}
	return -1
}

// parseExtra fills dst; live = a session is running.
func parseExtra(ph, gr []byte, dst []float32) (live bool) {
	if len(ph) < extraPhysics || len(gr) < extraGraphics {
		return false
	}
	car := playerCar(gr)
	for i, f := range extraFields {
		dst[i] = float32(fieldValue(f, ph, gr, car))
	}
	return i32(gr, gStatus) == 2
}

// fieldValue reads one value; car is the player's place in the car positions.
func fieldValue(f extraField, ph, gr []byte, car int) float64 {
	v := 0.0
	switch {
	case f.page == 'c':
		if car >= 0 {
			v = f32(gr, gCoords+12*car+f.off)
		}
	case f.page == 'b':
		v = float64(u8(gr, f.off))
	case f.page == 'e':
		v = float64(int8(gr[gElectronics+f.off]))
	case f.page == 'p':
		v = f32(ph, f.off)
	case f.isInt:
		v = float64(i32(gr, f.off))
	default:
		v = f32(gr, f.off)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		v = 0
	}
	return v
}

type extraReader struct {
	parse  func(ph, gr []byte, dst []float32) bool
	ph, gr *acc.View
	checks time.Time
	logged bool // a read that did not fit the layout was logged
}

// OpenExtra maps AC EVO's pages for the extra log.
func (g *Game) OpenExtra() (game.ExtraReader, error) { return openPages(parseExtra) }

// openPages maps AC EVO's physics and graphics pages; parse reads them.
func openPages(parse func(ph, gr []byte, dst []float32) bool) (game.ExtraReader, error) {
	if _, ok := gamekit.StartedAt(exe); !ok {
		return nil, errors.New("AC EVO is not running")
	}
	ph, err := acc.OpenView(evoPhysics, extraPhysics)
	if err != nil {
		return nil, err
	}
	gr, err := acc.OpenView(evoGraphics, extraGraphics+4)
	if err != nil {
		gr, err = acc.OpenView(evoGraphics, extraGraphics)
	}
	if err != nil {
		ph.Close()
		return nil, err
	}
	return &extraReader{parse: parse, ph: ph, gr: gr, checks: time.Now()}, nil
}

func (r *extraReader) Read(dst []float32) (live, ok bool) {
	if now := time.Now(); now.Sub(r.checks) > 5*time.Second { // the pages stay readable after the game closes
		r.checks = now
		if _, ok := gamekit.StartedAt(exe); !ok {
			return false, false
		}
	}
	gr := r.gr.Read()
	if err := pagesFit(gr, nil); err != nil {
		// pages changed by a game update: nothing rather than wrong numbers (D-279)
		if !r.logged {
			r.logged = true
			log.Printf("game AC EVO: extra log not recorded, the live data does not match SetupMan's layout: %v", err)
		}
		clear(dst)
		return false, true
	}
	return r.parse(r.ph.Read(), gr, dst), true
}

func (r *extraReader) Close() {
	r.ph.Close()
	r.gr.Close()
}
