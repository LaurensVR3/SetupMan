package ace

// SetupMan's own telemetry recording for AC EVO (owner 2026-12-13, D-328): AC EVO 0.10 writes no MoTeC files
// (issue #9), nor in free roam (issue #10), so SetupMan records the live data itself, as it does for AC. The
// physics page is ACC's (and AC's), so the channels and their names are the ones SetupMan records for AC.

import "setupman/internal/game"

// recField is a recorded value: raw × scale + add.
type recField struct {
	extraField
	scale, add float64
}

var motecWheels = [4]string{"LF", "RF", "LR", "RR"} // ACC's MoTeC names; the pages hold FL FR RL RR

var recordFields = func() []recField {
	p := func(name, unit string, off int, scale, add float64) recField {
		return recField{extraField{name, unit, 'p', off, false}, scale, add}
	}
	pi := func(name, unit string, off int, scale, add float64) recField { // an int of the physics page
		return recField{extraField{name, unit, 'i', off, true}, scale, add}
	}
	f := []recField{
		{extraField{"TIME", "s", 'g', gCurrentMs, true}, 0.001, 0}, // the lap clock, as in ACC's files
		{extraField{"_LAPS", "", 'g', gLaps, true}, 1, 0},
		{extraField{"_LAST_LAP", "ms", 'g', gLastMs, true}, 1, 0},
		p("SPEED", "m/s", pSpeed, 1/3.6, 0),
		p("THROTTLE", "%", 4, 100, 0),
		p("BRAKE", "%", 8, 100, 0),
		p("CLUTCH", "%", 364, 100, 0),
		p("STEER", "%", 24, 100, 0),
		pi("GEAR", "", 16, 1, -1),
		pi("RPMS", "rpm", 20, 1, 0),
		p("TC", "", 204, 1, 0),
		p("ABS", "", 252, 1, 0),
		p("G_LAT", "G", 44, 1, 0),
		p("G_LON", "G", 52, 1, 0),
		p("ROTY", "rad/s", 300, 1, 0),
	}
	for _, w := range []struct {
		name, unit string
		off        int
		scale      float64
	}{{"SUS_TRAVEL", "mm", 184, 1000}, {"BRAKE_TEMP", "C", 348, 1}, {"TYRE_PRESS", "psi", pPress, 1}, {"TYRE_TAIR", "C", pCore, 1}} {
		for i, s := range motecWheels {
			f = append(f, p(w.name+"_"+s, w.unit, w.off+4*i, w.scale, 0))
		}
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
