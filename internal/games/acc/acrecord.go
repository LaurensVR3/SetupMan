package acc

// Telemetry recording for Assetto Corsa (spec D-204). AC writes no telemetry files of its own, so
// SetupMan records AC's shared memory into MoTeC files itself, with the channel names ACC's MoTeC
// files use: the Telemetry pages then work for AC as they do for ACC. Next to it, AC gets the same
// small extra log as ACC (D-162) with the values that are not in those files (car position, fuel …).
//
// Offsets from Kunos' "Assetto Corsa Shared Memory" documentation (structs packed to 4 bytes):
//
//	physics:  gas 4 · brake 8 · fuel 12 · gear 16 (int, 0 = R, 1 = N) · rpms 20 (int) · steerAngle 24 (-1 … 1) ·
//	          speedKmh 28 · accG[3] 44 (x lateral, y vertical, z longitudinal, in G) · wheelSlip[4] 56 ·
//	          wheelsPressure[4] 88 · tyreWear[4] 120 · tyreCoreTemperature[4] 152 · suspensionTravel[4] 184 (m) ·
//	          tc 204 · heading 208 · pitch 212 · roll 216 · abs 252 · rideHeight[2] 268 · airTemp 288 ·
//	          roadTemp 292 · localAngularVel[3] 296 (rad/s; y = yaw) · brakeTemp[4] 348 · clutch 364 · brakeBias 564
//	graphics: status 4 · completedLaps 132 · iCurrentTime 140 · iLastTime 144 · normalizedCarPosition 248 ·
//	          carCoordinates[3] 252 · isInPitLane 276
//
// The physics offsets are the same ones SetupMan already reads for ACC (ACC's live data started as
// a copy of AC's). Signs and the steering range are to be checked on the rig (R-40).

import "setupman/internal/game"

const (
	acPhysicsSize  = physicsReadSize // 568: up to brakeBias
	acGraphicsSize = 280             // acLayout.graphicsReadSize
)

// acField is one value read from AC's pages: raw × scale + add.
type acField struct {
	name, unit string
	page       byte // 'p' physics, 'g' graphics
	off        int
	isInt      bool
	scale, add float32
}

// motecWheels: ACC's MoTeC files end per-wheel channels in LF, RF, LR, RR (AC's arrays are FL FR RL RR).
var motecWheels = [4]string{"LF", "RF", "LR", "RR"}

func wheelFields(f []acField, name, unit string, off int, scale float32, suffix [4]string) []acField {
	for i, s := range suffix {
		f = append(f, acField{name: name + "_" + s, unit: unit, page: 'p', off: off + 4*i, scale: scale})
	}
	return f
}

// acRecordFields: the recorded channels. Names starting with "_" are read for the recorder only
// (to make lap times exact) and not written to the file.
var acRecordFields = append([]acField{
	{name: "TIME", unit: "s", page: 'g', off: offCurrentLapMs, isInt: true, scale: 0.001}, // the lap clock, as in ACC's files
	{name: "_LAPS", page: 'g', off: offCompletedLaps, isInt: true, scale: 1},
	{name: "_LAST_LAP", unit: "ms", page: 'g', off: offLastLapMs, isInt: true, scale: 1},
}, recordPhysics...)

// recordPhysics: the recorded channels of the physics page, the same in AC, ACC and AC EVO.
var recordPhysics = func() []acField {
	f := []acField{
		{name: "SPEED", unit: "m/s", page: 'p', off: offSpeedKmh, scale: 1 / 3.6},
		{name: "THROTTLE", unit: "%", page: 'p', off: 4, scale: 100},
		{name: "BRAKE", unit: "%", page: 'p', off: 8, scale: 100},
		{name: "CLUTCH", unit: "%", page: 'p', off: 364, scale: 100},
		{name: "STEER", unit: "%", page: 'p', off: 24, scale: 100}, // AC gives the steering input, not the wheel angle
		{name: "GEAR", page: 'p', off: 16, isInt: true, scale: 1, add: -1},
		{name: "RPMS", unit: "rpm", page: 'p', off: 20, isInt: true, scale: 1},
		{name: "TC", page: 'p', off: 204, scale: 1},
		{name: "ABS", page: 'p', off: 252, scale: 1},
		{name: "G_LAT", unit: "G", page: 'p', off: 44, scale: 1},
		{name: "G_LON", unit: "G", page: 'p', off: 52, scale: 1},
		{name: "ROTY", unit: "rad/s", page: 'p', off: 300, scale: 1},
	}
	f = wheelFields(f, "SUS_TRAVEL", "mm", 184, 1000, motecWheels)
	f = wheelFields(f, "BRAKE_TEMP", "C", 348, 1, motecWheels)
	f = wheelFields(f, "TYRE_PRESS", "psi", offPressures, 1, motecWheels)
	f = wheelFields(f, "TYRE_TAIR", "C", 152, 1, motecWheels)
	return f
}()

// PageField is a value of the physics page SetupMan records: raw × Scale + Add (Int: a 32-bit integer, else a float).
type PageField struct {
	Name, Unit string
	Off        int
	Int        bool
	Scale, Add float32
}

// RecordPhysics lists the physics page values SetupMan records for AC and ACC (D-204, D-328). AC EVO's physics page
// has the same layout, so AC EVO records the same ones; only the lap clock is elsewhere in its graphics page.
func RecordPhysics() []PageField {
	out := make([]PageField, len(recordPhysics))
	for i, f := range recordPhysics {
		out[i] = PageField{f.name, f.unit, f.off, f.isInt, f.scale, f.add}
	}
	return out
}

// acExtraFields: AC's extra log (D-162): what the recorded MoTeC channels don't have.
// AC has no lap-valid flag, slip angle, brake pressure or brake wear in its shared memory.
var acExtraFields = func() []acField {
	f := []acField{
		{name: "LAP", page: 'g', off: offCompletedLaps, isInt: true, scale: 1},
		{name: "LAP_TIME", unit: "ms", page: 'g', off: offCurrentLapMs, isInt: true, scale: 1},
		{name: "LAST_LAP", unit: "ms", page: 'g', off: offLastLapMs, isInt: true, scale: 1},
		{name: "LAP_POS", page: 'g', off: offLapProgress, scale: 1},
		{name: "PIT_LANE", page: 'g', off: 276, isInt: true, scale: 1},
		{name: "FUEL", unit: "L", page: 'p', off: offFuel, scale: 1},
		{name: "HEADING", unit: "rad", page: 'p', off: 208, scale: 1},
		{name: "PITCH", unit: "rad", page: 'p', off: 212, scale: 1},
		{name: "ROLL", unit: "rad", page: 'p', off: 216, scale: 1},
		{name: "RIDE_HEIGHT_F", page: 'p', off: 268, scale: 1},
		{name: "RIDE_HEIGHT_R", page: 'p', off: 272, scale: 1},
		{name: "AIR_TEMP", unit: "°C", page: 'p', off: offAirTemp, scale: 1},
		{name: "ROAD_TEMP", unit: "°C", page: 'p', off: offRoadTemp, scale: 1},
		{name: "BRAKE_BIAS", page: 'p', off: offBrakeBias, scale: 1},
	}
	f = wheelFields(f, "WHEEL_SLIP", "", 56, 1, extraWheels)
	f = wheelFields(f, "TYRE_WEAR", "", 120, 1, extraWheels)
	return append(f, // car position last, as in ACC's extra log
		acField{name: "POS_X", unit: "m", page: 'g', off: 252, scale: 1},
		acField{name: "POS_Y", unit: "m", page: 'g', off: 256, scale: 1},
		acField{name: "POS_Z", unit: "m", page: 'g', off: 260, scale: 1})
}()

func acChannels(fields []acField) []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(fields))
	for i, f := range fields {
		out[i] = game.ExtraChannel{Name: f.name, Unit: f.unit}
	}
	return out
}

// parseAC fills dst from AC's two pages; live = a session is running (not menus, pause or replay).
func parseAC(fields []acField, phys, graph []byte, dst []float32) (live bool) {
	if len(phys) < acPhysicsSize || len(graph) < acGraphicsSize {
		return false
	}
	for i, f := range fields {
		b := phys
		if f.page == 'g' {
			b = graph
		}
		var v float32
		if f.isInt {
			v = float32(i32(b, f.off))
		} else {
			v = float32(f32(b, f.off))
		}
		dst[i] = v*f.scale + f.add
	}
	return i32(graph, offStatus) == statusLive
}

// RecordChannels lists the channels SetupMan records for AC (D-204).
func (s *ACLive) RecordChannels() []game.ExtraChannel { return acChannels(acRecordFields) }

// ExtraChannels lists AC's extra log (D-162).
func (s *ACLive) ExtraChannels() []game.ExtraChannel { return acChannels(acExtraFields) }

// OpenRecord opens AC's live data for recording.
func (s *ACLive) OpenRecord() (game.ExtraReader, error) { return s.open(acRecordFields) }

// OpenExtra opens AC's live data for the extra log.
func (s *ACLive) OpenExtra() (game.ExtraReader, error) { return s.open(acExtraFields) }

// RecordChannels: SetupMan records ACC too, next to ACC's own MoTeC files (owner 2026-12-13, D-328). The
// physics values and the lap clock, laps and last lap of the graphics page sit where AC has them.
func (g *Game) RecordChannels() []game.ExtraChannel { return acChannels(acRecordFields) }

// OpenRecord opens ACC's live data for SetupMan's own recording (D-328).
func (g *Game) OpenRecord() (game.ExtraReader, error) {
	return openFields([]string{accProcess}, acRecordFields)
}
