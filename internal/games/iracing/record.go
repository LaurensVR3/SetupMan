package iracing

// Telemetry for iRacing (D-281). iRacing writes its own .ibt files only when the driver switches disk telemetry
// on, in a format the Telemetry pages don't read; SetupMan records the live data itself, as for AC and LMU
// (D-204, D-268): 50 times per second into MoTeC files with the channel names ACC's files use, plus the extra
// log (D-162). iRacing's live data has no car position (only its .ibt files have latitude and longitude), so the
// track map is worked out from speed and yaw rate.

import (
	"errors"
	"math"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

const gravity = 9.80665

func checkRunning() (running, known bool) { return gamekit.Check(exes...) }

// running: whether the simulator runs (if the process list can't be read, the shared memory decides).
func running() bool {
	r, known := checkRunning()
	return r || !known
}

type channel struct {
	name, unit string
	get        func(r row) float64
}

func v(name string, scale float64) func(r row) float64 {
	return func(r row) float64 { return r.f(name) * scale }
}

// recordChannels: the MoTeC file. "_" channels make the lap times exact and are not written.
var recordChannels = []channel{
	{"TIME", "s", func(r row) float64 { return r.f("LapCurrentLapTime") }},
	{"_LAPS", "", func(r row) float64 { return r.f("LapCompleted") }},
	{"_LAST_LAP", "ms", func(r row) float64 {
		if l := r.f("LapLastLapTime"); l > 0 {
			return l * 1000
		}
		return -1
	}},
	{"SPEED", "m/s", v("Speed", 1)},
	{"THROTTLE", "%", v("Throttle", 100)},
	{"BRAKE", "%", v("Brake", 100)},
	{"CLUTCH", "%", func(r row) float64 { return (1 - r.f("Clutch")) * 100 }}, // iRacing: 1 = engaged (pedal up)
	{"STEER", "%", func(r row) float64 {
		if m := r.f("SteeringWheelAngleMax"); m > 0.1 {
			return r.f("SteeringWheelAngle") / m * 100
		}
		return r.f("SteeringWheelAngle") * 57.29578 // degrees when the lock is unknown
	}},
	{"GEAR", "", v("Gear", 1)},
	{"RPMS", "rpm", v("RPM", 1)},
	{"TC", "", v("dcTractionControl", 1)},
	{"ABS", "", v("dcABS", 1)},
	// iRacing's axes: x forward, y left, z up: sideways G and yaw rate are positive to the left, as SetupMan expects
	{"G_LAT", "G", v("LatAccel", 1/gravity)},
	{"G_LON", "G", v("LongAccel", 1/gravity)},
	{"ROTY", "rad/s", v("YawRate", 1)},
}

// extraChannels: the extra log, with LAP, LAP_TIME and LAST_LAP to line it up with the laps.
var extraChannels = []channel{
	{"LAP", "", v("LapCompleted", 1)},
	{"LAP_TIME", "ms", v("LapCurrentLapTime", 1000)},
	{"LAST_LAP", "ms", func(r row) float64 {
		if l := r.f("LapLastLapTime"); l > 0 {
			return l * 1000
		}
		return -1
	}},
	{"LAP_POS", "", v("LapDistPct", 1)},
	{"LAP_VALID", "", nil}, // filled by the reader (SetupMan's own rule, live.go)
	{"PIT_LANE", "", v("OnPitRoad", 1)},
	{"FUEL", "L", v("FuelLevel", 1)},
	{"AIR_TEMP", "°C", v("AirTemp", 1)},
	{"ROAD_TEMP", "°C", v("TrackTempCrew", 1)},
	{"BRAKE_BIAS", "%", v("dcBrakeBias", 1)},
	{"TC_LEVEL", "", v("dcTractionControl", 1)},
	{"ABS_LEVEL", "", v("dcABS", 1)},
	{"ABS_ACTIVE", "", v("BrakeABSactive", 1)},
}

func gameChannels(cs []channel) []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(cs))
	for i, c := range cs {
		out[i] = game.ExtraChannel{Name: c.name, Unit: c.unit}
	}
	return out
}

// RecordChannels lists the channels SetupMan records into MoTeC files for iRacing.
func (g *Game) RecordChannels() []game.ExtraChannel { return gameChannels(recordChannels) }

// ExtraChannels lists iRacing's extra log.
func (g *Game) ExtraChannels() []game.ExtraChannel { return gameChannels(extraChannels) }

// OpenRecord opens iRacing's live data for recording.
func (g *Game) OpenRecord() (game.ExtraReader, error) { return open(recordChannels) }

// OpenExtra opens iRacing's live data for the extra log.
func (g *Game) OpenExtra() (game.ExtraReader, error) { return open(extraChannels) }

type reader struct {
	view    *acc.View
	st      liveState
	chans   []channel
	checked time.Time
	clock   float64
	movedAt time.Time
}

func open(chans []channel) (game.ExtraReader, error) {
	if !running() {
		return nil, errors.New("iRacing is not running")
	}
	v, size, err := openView(0)
	if err != nil {
		return nil, err
	}
	return &reader{view: v, st: liveState{size: size}, chans: chans, checked: time.Now()}, nil
}

func (rd *reader) Read(dst []float32) (live, ok bool) {
	now := time.Now()
	if now.Sub(rd.checked) > 5*time.Second {
		rd.checked = now
		if !running() {
			return false, false
		}
	}
	snap, ok := readSnapshot(rd.view, &rd.st)
	if !ok || snap.h.Status&statusConnected == 0 || snap.row.vars == nil {
		clear(dst)
		return false, true
	}
	r := snap.row
	if c := r.f("SessionTime"); c != rd.clock {
		rd.clock, rd.movedAt = c, now
	}
	live = r.bit("IsOnTrack") && !r.bit("IsReplayPlaying") && now.Sub(rd.movedAt) < 500*time.Millisecond
	// lap valid by SetupMan's rule (live.go): no incident point and not off the track during the lap
	laps, inc := r.i("LapCompleted"), r.i("PlayerCarMyIncidentCount")
	if laps != rd.st.lap {
		rd.st.lap, rd.st.incidents, rd.st.offTrack = laps, inc, false
	}
	if r.has("PlayerTrackSurface") && r.i("PlayerTrackSurface") == 0 {
		rd.st.offTrack = true
	}
	for i, c := range rd.chans {
		var val float64
		if c.get == nil { // LAP_VALID
			if inc <= rd.st.incidents && !rd.st.offTrack {
				val = 1
			}
		} else {
			val = c.get(r)
		}
		if math.IsNaN(val) || math.IsInf(val, 0) {
			val = 0
		}
		dst[i] = float32(val)
	}
	return live, true
}

func (rd *reader) Close() { rd.view.Close() }
