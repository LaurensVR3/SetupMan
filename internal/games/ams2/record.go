package ams2

// Telemetry for AMS2 (D-283): AMS2 writes no telemetry files, so SetupMan records its live data, as for AC, LMU,
// iRacing and RaceRoom (D-204): 50 times per second into MoTeC files with the channel names ACC's files use, plus
// the extra log (D-162) with the car's position for the track map. AMS2's axes, as rFactor's: x left, y up,
// z to the rear (as CrewChief reads them).

import (
	"errors"
	"math"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

type channel struct {
	name, unit string
	get        func(b []byte) float64
}

func fl(o int, scale float64) func(b []byte) float64 {
	return func(b []byte) float64 { return f32(b, o) * scale }
}

var motecWheels = [4]string{"LF", "RF", "LR", "RR"}
var extraWheels = [4]string{"FL", "FR", "RL", "RR"}

func wheelChans(out []channel, name, unit string, suffix [4]string, o int, scale float64) []channel {
	for w, sfx := range suffix {
		oo := o + 4*w
		out = append(out, channel{name + "_" + sfx, unit, fl(oo, scale)})
	}
	return out
}

func laps(b []byte) float64 {
	if p := player(b); p >= 0 {
		return float64(u32(b, p+pLapsComplete))
	}
	return 0
}

func lastLapMs(b []byte) float64 {
	if l := f32(b, oLastLapTime); l > 0 {
		return l * 1000
	}
	return -1
}

func lapPos(b []byte) float64 {
	if p, length := player(b), f32(b, oTrackLength); p >= 0 && length > 100 {
		return f32(b, p+pLapDistance) / length
	}
	return 0
}

func playerPos(c int) func(b []byte) float64 {
	return func(b []byte) float64 {
		if p := player(b); p >= 0 {
			return f32(b, p+pWorldPos+4*c)
		}
		return 0
	}
}

var recordChannels = func() []channel {
	c := []channel{
		{"TIME", "s", func(b []byte) float64 { return math.Max(0, f32(b, oCurrentTime)) }},
		{"_LAPS", "", laps},
		{"_LAST_LAP", "ms", lastLapMs},
		{"SPEED", "m/s", fl(oSpeed, 1)},
		{"THROTTLE", "%", fl(oUnfThrottle, 100)},
		{"BRAKE", "%", fl(oUnfBrake, 100)},
		{"CLUTCH", "%", fl(oUnfClutch, 100)},
		{"STEER", "%", fl(oUnfSteering, 100)},
		{"GEAR", "", func(b []byte) float64 { return float64(i32(b, oGear)) }},
		{"RPMS", "rpm", fl(oRpm, 1)},
		{"TC", "", func(b []byte) float64 { return float64(i32(b, oTractionSetting)) }},
		{"ABS", "", func(b []byte) float64 { return float64(i32(b, oAntiLockSetting)) }},
		{"G_LAT", "G", fl(oLocalAccel, -1/gravity)},
		{"G_LON", "G", fl(oLocalAccel+8, -1/gravity)},
		{"ROTY", "rad/s", fl(oAngularVelocity+4, 1)},
	}
	c = wheelChans(c, "SUS_TRAVEL", "mm", motecWheels, oSuspensionTravel, 1000)
	c = wheelChans(c, "BRAKE_TEMP", "C", motecWheels, oBrakeTemp, 1)
	for w, sfx := range motecWheels {
		o := oAirPressure + 4*w
		c = append(c, channel{"TYRE_PRESS_" + sfx, "psi", func(b []byte) float64 { return pressurePsi(f32(b, o)) }})
	}
	c = wheelChans(c, "TYRE_TAIR", "C", motecWheels, oTyreTemp, 1)
	return c
}()

var extraChannels = func() []channel {
	c := []channel{
		{"LAP", "", laps},
		{"LAP_TIME", "ms", func(b []byte) float64 { return math.Max(0, f32(b, oCurrentTime)) * 1000 }},
		{"LAST_LAP", "ms", lastLapMs},
		{"LAP_POS", "", lapPos},
		{"LAP_VALID", "", func(b []byte) float64 {
			if b[oLapInvalidated] == 0 {
				return 1
			}
			return 0
		}},
		{"PIT_LANE", "", func(b []byte) float64 {
			if m := u32(b, oPitMode); m >= pitDrivingIn && m <= pitDrivingOut {
				return 1
			}
			return 0
		}},
		{"FUEL", "L", func(b []byte) float64 { return f32(b, oFuelLevel) * f32(b, oFuelCapacity) }},
		{"AIR_TEMP", "°C", fl(oAmbientTemp, 1)},
		{"ROAD_TEMP", "°C", fl(oTrackTemp, 1)},
		{"BRAKE_BIAS", "%", fl(oBrakeBias, 100)},
		{"TC_LEVEL", "", func(b []byte) float64 { return float64(i32(b, oTractionSetting)) }},
		{"ABS_LEVEL", "", func(b []byte) float64 { return float64(i32(b, oAntiLockSetting)) }},
		{"RAIN", "", fl(oRainDensity, 1)},
	}
	c = wheelChans(c, "TYRE_WEAR", "", extraWheels, oTyreWear, 1)
	c = wheelChans(c, "TYRE_TEMP", "°C", extraWheels, oTyreTemp, 1)
	return append(c, // car position last, as in ACC's extra log
		channel{"POS_X", "m", playerPos(0)},
		channel{"POS_Y", "m", playerPos(1)},
		channel{"POS_Z", "m", playerPos(2)})
}()

func gameChannels(cs []channel) []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(cs))
	for k, c := range cs {
		out[k] = game.ExtraChannel{Name: c.name, Unit: c.unit}
	}
	return out
}

// RecordChannels lists the channels SetupMan records into MoTeC files for AMS2.
func (g *Game) RecordChannels() []game.ExtraChannel { return gameChannels(recordChannels) }

// ExtraChannels lists AMS2's extra log.
func (g *Game) ExtraChannels() []game.ExtraChannel { return gameChannels(extraChannels) }

// OpenRecord opens AMS2's live data for recording.
func (g *Game) OpenRecord() (game.ExtraReader, error) { return open(recordChannels) }

// OpenExtra opens AMS2's live data for the extra log.
func (g *Game) OpenExtra() (game.ExtraReader, error) { return open(extraChannels) }

func running() bool {
	r, known := gamekit.Check(exes...)
	return r || !known
}

type reader struct {
	view    *acc.View
	chans   []channel
	buf     []byte
	checked time.Time
}

func open(chans []channel) (game.ExtraReader, error) {
	if !running() {
		return nil, errors.New("AMS2 is not running")
	}
	v, err := acc.OpenView(mapName, blockSize)
	if err != nil {
		return nil, err
	}
	r := &reader{view: v, chans: chans, buf: make([]byte, blockSize), checked: time.Now()}
	if !snapshot(v, r.buf) || fits(r.buf) != nil {
		v.Close()
		return nil, errors.New("AMS2's live data doesn't match SetupMan's layout")
	}
	return r, nil
}

func (r *reader) Read(dst []float32) (live, ok bool) {
	now := time.Now()
	if now.Sub(r.checked) > 5*time.Second {
		r.checked = now
		if !running() {
			return false, false
		}
	}
	if !snapshot(r.view, r.buf) {
		return false, true // being written: the next read will do
	}
	b := r.buf
	live = u32(b, oGameState) == gamePlaying && u32(b, oPitMode) != pitInGarage
	for k, c := range r.chans {
		v := c.get(b)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			v = 0
		}
		dst[k] = float32(v)
	}
	return live, true
}

func (r *reader) Close() { r.view.Close() }
