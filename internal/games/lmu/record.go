package lmu

// Telemetry for LMU (D-263 step 3, D-267). LMU's own telemetry files are DuckDB databases, which pure Go can't
// read, so SetupMan records the live data itself, as for AC (D-204): 50 times per second into MoTeC files
// with the channel names ACC's files use, and next to it the extra log (D-162) with what those files lack
// (car position for the track map and 3D view, fuel, lap valid …). Only the parts of the block that are
// needed are copied: the player's telemetry, the session info and the cars' scoring.

import (
	"errors"
	"log"
	"math"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

// frame is one reading: the player's telemetry, the session info and the player's scoring entry.
type frame struct {
	tel, info, sc []byte
	lastMs        float64 // the last lap time (ms) as the recorded laps have it: LMU's own or SetupMan's (D-267)
}

func (f *frame) t(name string) int      { return telemT.offset[name] }
func (f *frame) s(name string) int      { return vehScoringT.offset[name] }
func (f *frame) i(name string) int      { return scoringInfoT.offset[name] }
func (f *frame) td(name string) float64 { return f64(f.tel, f.t(name)) }
func (f *frame) wheel(i int, name string) float64 {
	return f64(f.tel, f.t("mWheels")+i*wheelT.size+wheelT.offset[name])
}
func (f *frame) vec(b []byte, o, axis int) float64 { return f64(b, o+8*axis) }

// lapClock: seconds into the lap, from the telemetry's own clock (updated with every reading, unlike
// the scoring's estimate).
func (f *frame) lapClock() float64 { return f.td("mElapsedTime") - f.td("mLapStartET") }

const gravity = 9.80665

// channel is one recorded value.
type channel struct {
	name, unit string
	get        func(f *frame) float64
}

// motecWheels: per-wheel MoTeC channels end in LF, RF, LR, RR; extra-log ones in FL, FR, RL, RR. LMU's
// wheels are in that order (front left, front right, rear left, rear right).
var motecWheels = [4]string{"LF", "RF", "LR", "RR"}
var extraWheels = [4]string{"FL", "FR", "RL", "RR"}

func wheelChans(out []channel, name, unit string, suffix [4]string, get func(f *frame, i int) float64) []channel {
	for i, s := range suffix {
		i := i
		out = append(out, channel{name + "_" + s, unit, func(f *frame) float64 { return get(f, i) }})
	}
	return out
}

// recordChannels: the MoTeC file. Names starting with "_" make lap times exact and are not written.
// rF2's axes: x left, y up, z to the rear.
var recordChannels = func() []channel {
	c := []channel{
		{"TIME", "s", (*frame).lapClock},
		{"_LAPS", "", func(f *frame) float64 { return float64(le16(f.sc, f.s("mTotalLaps"))) }},
		{"_LAST_LAP", "ms", func(f *frame) float64 { return f.lastMs }}, // makes the file's lap times those of the recorded laps
		{"SPEED", "m/s", func(f *frame) float64 {
			o := f.t("mLocalVel")
			return math.Sqrt(f.vec(f.tel, o, 0)*f.vec(f.tel, o, 0) + f.vec(f.tel, o, 1)*f.vec(f.tel, o, 1) + f.vec(f.tel, o, 2)*f.vec(f.tel, o, 2))
		}},
		{"THROTTLE", "%", func(f *frame) float64 { return f.td("mUnfilteredThrottle") * 100 }},
		{"BRAKE", "%", func(f *frame) float64 { return f.td("mUnfilteredBrake") * 100 }},
		{"CLUTCH", "%", func(f *frame) float64 { return f.td("mUnfilteredClutch") * 100 }},
		{"STEER", "%", func(f *frame) float64 { return f.td("mUnfilteredSteering") * 100 }}, // the input, as AC
		{"GEAR", "", func(f *frame) float64 { return float64(le32(f.tel, f.t("mGear"))) }},  // -1 reverse, 0 neutral
		{"RPMS", "rpm", func(f *frame) float64 { return f.td("mEngineRPM") }},
		{"TC", "", func(f *frame) float64 { return float64(f.tel[f.t("mTC")]) }},
		{"ABS", "", func(f *frame) float64 { return float64(f.tel[f.t("mABS")]) }},
		// sideways and forward acceleration in G: the same sign as yaw rate × speed, positive when speeding up
		{"G_LAT", "G", func(f *frame) float64 { return -f.vec(f.tel, f.t("mLocalAccel"), 0) / gravity }},
		{"G_LON", "G", func(f *frame) float64 { return -f.vec(f.tel, f.t("mLocalAccel"), 2) / gravity }},
		{"ROTY", "rad/s", func(f *frame) float64 { return f.vec(f.tel, f.t("mLocalRot"), 1) }},
	}
	c = wheelChans(c, "SUS_TRAVEL", "mm", motecWheels, func(f *frame, i int) float64 { return f.wheel(i, "mSuspensionDeflection") * 1000 })
	c = wheelChans(c, "BRAKE_TEMP", "C", motecWheels, func(f *frame, i int) float64 { return f.wheel(i, "mBrakeTemp") - 273.15 }) // Kelvin, though the header says Celsius (D-268)
	c = wheelChans(c, "TYRE_PRESS", "psi", motecWheels, func(f *frame, i int) float64 { return f.wheel(i, "mPressure") * 0.1450377 })
	c = wheelChans(c, "TYRE_TAIR", "C", motecWheels, func(f *frame, i int) float64 { return f.wheel(i, "mTireCarcassTemperature") - 273.15 })
	return c
}()

// extraChannels: the extra log (D-162), with LAP, LAP_TIME and LAST_LAP to line it up with the laps.
var extraChannels = func() []channel {
	b := func(name string) func(f *frame) float64 {
		return func(f *frame) float64 { return float64(f.tel[f.t(name)]) }
	}
	c := []channel{
		{"LAP", "", func(f *frame) float64 { return float64(le16(f.sc, f.s("mTotalLaps"))) }},
		{"LAP_TIME", "ms", func(f *frame) float64 { return f.lapClock() * 1000 }},
		{"LAST_LAP", "ms", func(f *frame) float64 { return f.lastMs }},
		{"LAP_POS", "", func(f *frame) float64 {
			if total := f64(f.info, f.i("mLapDist")); total > 100 {
				return f64(f.sc, f.s("mLapDist")) / total
			}
			return 0
		}},
		{"LAP_VALID", "", func(f *frame) float64 {
			if f.sc[f.s("mCountLapFlag")] == 2 && f.tel[f.t("mLapInvalidated")] == 0 {
				return 1
			}
			return 0
		}},
		{"PIT_LANE", "", func(f *frame) float64 { return float64(f.sc[f.s("mInPits")]) }},
		{"FUEL", "L", func(f *frame) float64 { return f.td("mFuel") }},
		{"AIR_TEMP", "°C", func(f *frame) float64 { return f64(f.info, f.i("mAmbientTemp")) }},
		{"ROAD_TEMP", "°C", func(f *frame) float64 { return f64(f.info, f.i("mTrackTemp")) }},
		{"BRAKE_BIAS", "%", func(f *frame) float64 { return (1 - f.td("mRearBrakeBias")) * 100 }},
		{"TC_ACTIVE", "", b("mTCActive")},
		{"ABS_ACTIVE", "", b("mABSActive")},
		{"TC_LEVEL", "", b("mTC")},
		{"ABS_LEVEL", "", b("mABS")},
		{"ENGINE_MAP", "", b("mMotorMap")},
		{"RIDE_HEIGHT_F", "m", func(f *frame) float64 { return f.td("mFrontRideHeight") }},
		{"RIDE_HEIGHT_R", "m", func(f *frame) float64 { return f.td("mRearRideHeight") }},
		{"DOWNFORCE_F", "N", func(f *frame) float64 { return f.td("mFrontDownforce") }},
		{"DOWNFORCE_R", "N", func(f *frame) float64 { return f.td("mRearDownforce") }},
	}
	c = wheelChans(c, "TYRE_WEAR", "", extraWheels, func(f *frame, i int) float64 { return f.wheel(i, "mWear") })
	c = wheelChans(c, "TYRE_TEMP", "°C", extraWheels, func(f *frame, i int) float64 { // the surface: inner, middle, outer
		o := f.t("mWheels") + i*wheelT.size + wheelT.offset["mTemperature"]
		return (f64(f.tel, o)+f64(f.tel, o+8)+f64(f.tel, o+16))/3 - 273.15
	})
	pos := func(f *frame) int { return f.t("mPos") }
	return append(c, // car position last, as in ACC's extra log
		channel{"POS_X", "m", func(f *frame) float64 { return f.vec(f.tel, pos(f), 0) }},
		channel{"POS_Y", "m", func(f *frame) float64 { return f.vec(f.tel, pos(f), 1) }},
		channel{"POS_Z", "m", func(f *frame) float64 { return f.vec(f.tel, pos(f), 2) }})
}()

func gameChannels(cs []channel) []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(cs))
	for i, c := range cs {
		out[i] = game.ExtraChannel{Name: c.name, Unit: c.unit}
	}
	return out
}

// RecordChannels lists the channels SetupMan records into MoTeC files for LMU.
func (g *Game) RecordChannels() []game.ExtraChannel { return gameChannels(recordChannels) }

// ExtraChannels lists LMU's extra log.
func (g *Game) ExtraChannels() []game.ExtraChannel { return gameChannels(extraChannels) }

// OpenRecord opens LMU's live data for recording.
func (g *Game) OpenRecord() (game.ExtraReader, error) { return open(recordChannels) }

// OpenExtra opens LMU's live data for the extra log.
func (g *Game) OpenExtra() (game.ExtraReader, error) { return open(extraChannels) }

// running: whether LMU's program runs (the block stays open after the game closes, D-266). If the
// process list can't be read, the block decides.
func running() bool {
	r, known := gamekit.Check(exe)
	return r || !known
}

type reader struct {
	view    *acc.View
	chans   []channel
	f       frame
	head    [3]byte
	slot    int // the player's place in the scoring (-1 = look it up)
	scBuf   []byte
	et      float64
	movedAt time.Time // the game clock last moved (a pause stops it)
	checked time.Time
	clock   liveClock // lap times, as in live.go
	logged  bool      // a read that did not fit the layout was logged
}

func open(chans []channel) (game.ExtraReader, error) {
	if !running() {
		return nil, errors.New("LMU is not running")
	}
	v, err := acc.OpenView(mapName, mapSize)
	if err != nil {
		return nil, err
	}
	return &reader{view: v, chans: chans, slot: -1, checked: time.Now(),
		f: frame{tel: make([]byte, telemT.size), info: make([]byte, scoringInfoT.size), sc: make([]byte, vehScoringT.size)}}, nil
}

// load copies the parts of the block needed now; false = no car on track (menus, loading).
func (r *reader) load() bool {
	if !r.view.ReadAt(r.head[:], objectT.at("telemetry")) || r.head[2] != 1 || int(r.head[1]) >= maxVehicles {
		return false
	}
	if !r.view.ReadAt(r.f.tel, offTelem+int(r.head[1])*telemT.size) || !r.view.ReadAt(r.f.info, offInfo) {
		return false
	}
	isPlayer := vehScoringT.offset["mIsPlayer"]
	if r.slot >= 0 && r.view.ReadAt(r.f.sc, offVehScoring+r.slot*vehScoringT.size) && r.f.sc[isPlayer] == 1 {
		return r.fits()
	}
	n := le32(r.f.info, scoringInfoT.offset["mNumVehicles"])
	if n <= 0 || n > maxVehicles {
		return false
	}
	if len(r.scBuf) < n*vehScoringT.size {
		r.scBuf = make([]byte, maxVehicles*vehScoringT.size)
	}
	all := r.scBuf[:n*vehScoringT.size]
	if !r.view.ReadAt(all, offVehScoring) {
		return false
	}
	for i := 0; i < n; i++ {
		if all[i*vehScoringT.size+isPlayer] == 1 {
			r.slot = i
			copy(r.f.sc, all[i*vehScoringT.size:])
			return r.fits()
		}
	}
	r.slot = -1
	return false
}

// fits: the parts read agree with SetupMan's layout (check.go); a block changed by a game update records nothing
// rather than wrong numbers (D-279). Logged once per recording.
func (r *reader) fits() bool {
	err := layoutFits(r.f.tel, r.f.info, r.f.sc)
	if err != nil && !r.logged {
		r.logged = true
		log.Printf("game LMU: telemetry not recorded, the live data does not match SetupMan's layout: %v", err)
	}
	return err == nil
}

func (r *reader) Read(dst []float32) (live, ok bool) {
	now := time.Now()
	if now.Sub(r.checked) > 5*time.Second {
		r.checked = now
		if !running() {
			return false, false
		}
	}
	if !r.load() {
		clear(dst)
		r.clock = liveClock{}
		return false, true
	}
	// driving: the session runs (not the monitor or garage screen) and the game clock moves (not paused)
	if et := r.f.td("mElapsedTime"); et != r.et {
		r.et, r.movedAt = et, now
	}
	live = r.f.info[r.f.i("mInRealtime")] == 1 && now.Sub(r.movedAt) < 500*time.Millisecond
	// the last lap's time worked out as the live data does it (live.go), so a lap SetupMan times itself
	// gets the same exact time in the file as in the recorded laps, and the two are linked (rig 2026-12-02)
	r.f.lastMs = float64(r.clock.lapTime(le16(r.f.sc, r.f.s("mTotalLaps")), f64(r.f.sc, r.f.s("mLapStartET")),
		f64(r.f.sc, r.f.s("mLastLapTime")), r.f.sc[r.f.s("mInGarageStall")] == 1, r.f.td("mElapsedTime")))
	if r.f.lastMs == 0 {
		r.f.lastMs = -1 // no time
	}
	for i, c := range r.chans {
		v := c.get(&r.f)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			v = 0
		}
		dst[i] = float32(v)
	}
	return live, true
}

func (r *reader) Close() { r.view.Close() }
