package ace

// SetupMan's own telemetry recording for AC EVO (owner 2026-12-13, D-328): AC EVO 0.10 writes no MoTeC files
// (issue #9), nor in free roam (issue #10), so SetupMan records the live data itself, as it does for AC. The
// physics page is ACC's (and AC's), so the channels and their names are the ones SetupMan records for AC.

import (
	"setupman/internal/game"
	"setupman/internal/games/acc"
)

// recField is a recorded value: raw × scale + add.
type recField struct {
	extraField
	scale, add float64
}

// recordFields: the lap clock from AC EVO's graphics page, then the physics values AC's recording has.
var recordFields = func() []recField {
	f := []recField{
		{extraField{"TIME", "s", 'g', gCurrentMs, true}, 0.001, 0}, // the lap clock, as in ACC's files
		{extraField{"_LAPS", "", 'g', gLaps, true}, 1, 0},
		{extraField{"_LAST_LAP", "ms", 'g', gLastMs, true}, 1, 0},
	}
	for _, p := range acc.RecordPhysics() {
		page := byte('p')
		if p.Int {
			page = 'i' // an int of the physics page
		}
		f = append(f, recField{extraField{p.Name, p.Unit, page, p.Off, p.Int}, float64(p.Scale), float64(p.Add)})
	}
	return f
}()

// RecordChannels lists what SetupMan records for AC EVO (D-328).
func (g *Game) RecordChannels() []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(recordFields))
	for i, f := range recordFields {
		out[i] = game.ExtraChannel{Name: f.name, Unit: f.unit}
	}
	return out
}

// OpenRecord maps AC EVO's pages for SetupMan's own recording (D-328).
func (g *Game) OpenRecord() (game.ExtraReader, error) { return openPages(parseRecord) }

// parseRecord fills dst; live = a session is running.
func parseRecord(ph, gr []byte, dst []float32) (live bool) {
	if len(ph) < extraPhysics || len(gr) < extraGraphics {
		return false
	}
	for i, f := range recordFields {
		v := 0.0
		if f.page == 'i' {
			v = float64(i32(ph, f.off))
		} else {
			v = fieldValue(f.extraField, ph, gr, -1)
		}
		dst[i] = float32(v*f.scale + f.add)
	}
	return i32(gr, gStatus) == 2
}
