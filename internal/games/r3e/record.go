package r3e

// Telemetry for RaceRoom (D-282): RaceRoom writes no telemetry files, so SetupMan records its live data, as for
// AC, LMU and iRacing (D-204): 50 times per second into MoTeC files with the channel names ACC's files use, plus
// the extra log (D-162) with the car's position for the track map. RaceRoom's axes, as rFactor's: x left, y up,
// z to the rear.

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

func sf(name string, scale float64) func(b []byte) float64 {
	return func(b []byte) float64 { return f(b, name) * scale }
}

func si(name string) func(b []byte) float64 {
	return func(b []byte) float64 { return float64(i(b, name)) }
}

// vec reads component c (0 x, 1 y, 2 z) of a vector of doubles in the player's data.
func vec(name string, c int) func(b []byte) float64 {
	return func(b []byte) float64 { return gamekit.F64(b, p(name)+8*c) }
}

var motecWheels = [4]string{"LF", "RF", "LR", "RR"}
var extraWheels = [4]string{"FL", "FR", "RL", "RR"}

func wheelChans(out []channel, name, unit string, suffix [4]string, get func(b []byte, w int) float64) []channel {
	for w, sfx := range suffix {
		w := w
		out = append(out, channel{name + "_" + sfx, unit, func(b []byte) float64 { return get(b, w) }})
	}
	return out
}

func lastLapMs(b []byte) float64 {
	if l := f(b, "lap_time_previous_self"); l > 0 {
		return l * 1000
	}
	return -1
}

func lapClock(b []byte) float64 { return math.Max(0, f(b, "lap_time_current_self")) }

var recordChannels = func() []channel {
	c := []channel{
		{"TIME", "s", lapClock},
		{"_LAPS", "", si("completed_laps")},
		{"_LAST_LAP", "ms", lastLapMs},
		{"SPEED", "m/s", sf("car_speed", 1)},
		{"THROTTLE", "%", sf("throttle_raw", 100)},
		{"BRAKE", "%", sf("brake_raw", 100)},
		{"CLUTCH", "%", sf("clutch_raw", 100)},
		{"STEER", "%", sf("steer_input_raw", 100)},
		{"GEAR", "", si("gear")},
		{"RPMS", "rpm", sf("engine_rps", 60/(2*math.Pi))}, // radians per second
		{"TC", "", si("traction_control_setting")},
		{"ABS", "", si("abs_setting")},
		{"G_LAT", "G", func(b []byte) float64 { return -vec("local_acceleration", 0)(b) / gravity }},
		{"G_LON", "G", func(b []byte) float64 { return -vec("local_acceleration", 2)(b) / gravity }},
		{"ROTY", "rad/s", vec("local_angular_velocity", 1)},
	}
	c = wheelChans(c, "SUS_TRAVEL", "mm", motecWheels, func(b []byte, w int) float64 { return gamekit.F64(b, p("suspension_deflection")+8*w) * 1000 })
	c = wheelChans(c, "BRAKE_TEMP", "C", motecWheels, brakeTemp)
	c = wheelChans(c, "TYRE_PRESS", "psi", motecWheels, func(b []byte, w int) float64 { return wheel(b, "tire_pressure", w) * kPaToPsi })
	c = wheelChans(c, "TYRE_TAIR", "C", motecWheels, tyreTemp)
	return c
}()

var extraChannels = func() []channel {
	c := []channel{
		{"LAP", "", si("completed_laps")},
		{"LAP_TIME", "ms", func(b []byte) float64 { return lapClock(b) * 1000 }},
		{"LAST_LAP", "ms", lastLapMs},
		{"LAP_POS", "", sf("lap_distance_fraction", 1)},
		{"LAP_VALID", "", func(b []byte) float64 {
			if i(b, "current_lap_valid") == 1 {
				return 1
			}
			return 0
		}},
		{"PIT_LANE", "", func(b []byte) float64 { return math.Max(0, float64(i(b, "in_pitlane"))) }},
		{"FUEL", "L", sf("fuel_left", 1)},
		{"BRAKE_BIAS", "%", func(b []byte) float64 {
			if bb := f(b, "brake_bias"); bb > 0 && bb < 1 {
				return (1 - bb) * 100
			}
			return 0
		}},
		{"TC_LEVEL", "", si("traction_control_setting")},
		{"ABS_LEVEL", "", si("abs_setting")},
		{"ENGINE_MAP", "", si("engine_map_setting")},
		{"TC_ACTIVE", "", sf("traction_control_percent", 0.01)},
	}
	c = wheelChans(c, "TYRE_WEAR", "", extraWheels, func(b []byte, w int) float64 { return wheel(b, "tire_wear", w) })
	c = wheelChans(c, "TYRE_TEMP", "°C", extraWheels, tyreTemp)
	return append(c, // car position last, as in ACC's extra log
		channel{"POS_X", "m", vec("position", 0)},
		channel{"POS_Y", "m", vec("position", 1)},
		channel{"POS_Z", "m", vec("position", 2)})
}()

func gameChannels(cs []channel) []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(cs))
	for k, c := range cs {
		out[k] = game.ExtraChannel{Name: c.name, Unit: c.unit}
	}
	return out
}

// RecordChannels lists the channels SetupMan records into MoTeC files for RaceRoom.
func (g *Game) RecordChannels() []game.ExtraChannel { return gameChannels(recordChannels) }

// ExtraChannels lists RaceRoom's extra log.
func (g *Game) ExtraChannels() []game.ExtraChannel { return gameChannels(extraChannels) }

// OpenRecord opens RaceRoom's live data for recording.
func (g *Game) OpenRecord() (game.ExtraReader, error) { return open(recordChannels) }

// OpenExtra opens RaceRoom's live data for the extra log.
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
	clock   float64
	movedAt time.Time
}

func open(chans []channel) (game.ExtraReader, error) {
	if !running() {
		return nil, errors.New("RaceRoom is not running")
	}
	v, err := acc.OpenView(mapName, readSize)
	if err != nil {
		return nil, err
	}
	r := &reader{view: v, chans: chans, buf: make([]byte, readSize), checked: time.Now()}
	if !v.ReadAt(r.buf, 0) || fits(r.buf) != nil {
		v.Close()
		return nil, errors.New("RaceRoom's live data doesn't match SetupMan's layout")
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
	if !r.view.ReadAt(r.buf, 0) {
		return false, false
	}
	b := r.buf
	if c := pd(b, "game_simulation_time"); c != r.clock {
		r.clock, r.movedAt = c, now
	}
	live = i(b, "game_in_menus") != 1 && i(b, "game_paused") != 1 && i(b, "game_in_replay") != 1 &&
		i(b, "game_player_in_garage") != 1 && now.Sub(r.movedAt) < 500*time.Millisecond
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
