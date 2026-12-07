package iracing

import (
	"errors"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
)

// iRacing's live data: the shared memory "Local\IRSDKMemMapFileName" (irsdk_defines.h). iRacing makes it while
// the simulator runs; it is read once per second, only while the simulator's program runs.
const (
	memMapName = `Local\IRSDKMemMapFileName`
	memMapSize = 1164 * 1024 // IRSDK_MEMMAPFILESIZE
)

// liveState is what the reader remembers between reads.
type liveState struct {
	size      int // the mapped size that worked
	numVars   int
	varOffset int
	bufLen    int
	vars      map[string]variable
	update    int // the session text's update count
	sess      Map
	sessionT  float64 // the game clock at the last read (a clock that stands still is a pause)
	lap       int     // laps completed at the last read
	incidents int     // the player's incident count at the start of this lap
	offTrack  bool    // off the track during this lap
	badLog    bool    // a header that doesn't fit was logged
	wasOn     bool    // the simulator ran at the last read (for reading its new telemetry files when it stops)
}

// openView maps iRacing's block, at its normal size or, when it is smaller, at the size it has.
func openView(size int) (*acc.View, int, error) {
	if size == 0 {
		size = memMapSize
	}
	v, err := acc.OpenView(memMapName, size)
	var small *acc.TooSmallError
	if errors.As(err, &small) && small.Have >= headerSize {
		size = small.Have
		v, err = acc.OpenView(memMapName, size)
	}
	return v, size, err
}

// snapshot is one consistent reading: the header, the variables and the newest row.
type snapshot struct {
	h   header
	row row
}

// readSnapshot reads the newest row; the row is read again when iRacing wrote it meanwhile (its tick moved).
func readSnapshot(v *acc.View, st *liveState) (snapshot, bool) {
	var s snapshot
	head := make([]byte, headerSize)
	for try := 0; try < 3; try++ {
		if !v.ReadAt(head, 0) {
			return s, false
		}
		h := parseHeader(head)
		if h.Status&statusConnected == 0 {
			s.h = h
			return s, true
		}
		if !h.plausible(st.size) {
			if !st.badLog {
				log.Printf("game iRacing: live data header doesn't fit SetupMan's layout (version %d, %d variables): not used", h.Ver, h.NumVars)
				st.badLog = true
			}
			return s, false
		}
		if st.vars == nil || h.NumVars != st.numVars || h.VarHeaderOffset != st.varOffset || h.BufLen != st.bufLen {
			vb := make([]byte, h.NumVars*varHeaderSize)
			if !v.ReadAt(vb, h.VarHeaderOffset) {
				return s, false
			}
			st.vars, st.numVars, st.varOffset, st.bufLen = parseVars(vb, h.NumVars, h.BufLen), h.NumVars, h.VarHeaderOffset, h.BufLen
		}
		i := h.latest()
		b := make([]byte, h.BufLen)
		if h.Bufs[i].Offset < 0 || !v.ReadAt(b, h.Bufs[i].Offset) {
			return s, false
		}
		again := make([]byte, headerSize)
		if v.ReadAt(again, 0) && parseHeader(again).Bufs[i].Tick == h.Bufs[i].Tick {
			s.h, s.row = h, row{vars: st.vars, b: b}
			return s, true
		}
	}
	return s, false
}

// readSession reads the session text again when iRacing changed it.
func readSession(v *acc.View, h header, st *liveState) bool {
	if st.sess != nil && h.SessionInfoUpdate == st.update {
		return false
	}
	b := make([]byte, h.SessionInfoLen)
	if !v.ReadAt(b, h.SessionInfoOffset) {
		return false
	}
	st.sess, st.update = ParseYAML(sessionText(b)), h.SessionInfoUpdate
	return true
}

// sessionKind names the session the player is in (SessionInfo.Sessions[SessionNum].SessionType).
func sessionKind(sess Map, num int) string {
	for _, s := range sess.Map("SessionInfo").List("Sessions") {
		if s.Str("SessionNum") != strconv.Itoa(num) {
			continue
		}
		t := strings.ToLower(s.Str("SessionType"))
		switch {
		case strings.Contains(t, "qualif"):
			return "qualifying"
		case strings.Contains(t, "race") || strings.Contains(t, "heat"):
			return "race"
		case strings.Contains(t, "warm"):
			return "warmup"
		case strings.Contains(t, "practice") || strings.Contains(t, "testing"):
			return "practice"
		}
	}
	return ""
}

// read takes one sample of the live data (called once per second while the simulator runs).
func (g *Game) read() acc.Sample {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	st := &g.lv
	v, size, err := openView(st.size)
	if err != nil {
		return acc.Sample{Absent: true}
	}
	defer v.Close()
	st.size = size
	snap, ok := readSnapshot(v, st)
	if !ok {
		return acc.Sample{}
	}
	if !st.wasOn {
		st.wasOn = true
		go g.watchEnd()
	}
	if snap.h.Status&statusConnected == 0 {
		st.sess = nil
		return acc.Sample{OK: true, T: game.Telemetry{Off: true, TC: -1, ABS: -1, Map: -1}}
	}
	if readSession(v, snap.h, st) {
		if g.learnSession(st.sess, "session", time.Time{}) {
			log.Printf("game iRacing: values of setup %q learned from the session", st.sess.PathStr("DriverInfo", "DriverSetupName"))
			g.notify()
		}
	}
	return parseLive(snap.row, st)
}

// watchEnd reads iRacing's new telemetry files once the simulator has closed (they are complete then).
func (g *Game) watchEnd() {
	for {
		time.Sleep(10 * time.Second)
		if running, known := checkRunning(); !running && known {
			g.liveMu.Lock()
			g.lv.wasOn = false
			g.liveMu.Unlock()
			time.Sleep(time.Minute)
			g.learnTelemetryFiles()
			return
		}
	}
}

const kPaToPsi = 0.1450377

// parseLive turns one row into a sample.
func parseLive(r row, st *liveState) acc.Sample {
	sess := st.sess
	t := game.Telemetry{TC: -1, ABS: -1, Map: -1}
	clock := r.f("SessionTime")
	moving := st.sessionT != 0 && clock != st.sessionT
	st.sessionT = clock
	onTrack := r.bit("IsOnTrack") && !r.bit("IsReplayPlaying")
	status := int32(1) // garage screen, replay or spectating
	if onTrack {
		status = 3 // paused (the clock stands still)
		if moving {
			status = 2
		}
	}
	t.Live = status == 2
	t.Session = sessionKind(sess, r.i("SessionNum"))
	t.Car, t.Track = playerCar(sess), sess.PathStr("WeekendInfo", "TrackName")
	di := sess.Map("DriverInfo")
	t.SetupName, t.SetupChanged = di.Str("DriverSetupName"), di.Str("DriverSetupIsModified") == "1"

	laps := r.i("LapCompleted")
	if laps >= 0 && laps < 5000 {
		t.CompletedLaps = laps
	}
	if last := r.f("LapLastLapTime"); last > 0 && last < 3600 {
		t.LastLapMs = int(math.Round(last * 1000))
	}
	if cur := r.f("LapCurrentLapTime"); cur >= 0 && cur < 3600 {
		t.CurrentLapMs, t.CurrentKnown = int(cur*1000), true
	}
	t.InPit = r.bit("PlayerCarInPitStall") || !r.bit("IsOnTrack")
	if r.has("OnPitRoad") {
		t.InPitLane, t.PitLaneKnown = r.bit("OnPitRoad"), true
	}
	// iRacing has no "lap valid" value: a lap counts as invalid once the player gets an incident point or leaves
	// the track during it (its own rule for practice and qualifying laps), D-281.
	inc := r.i("PlayerCarMyIncidentCount")
	if laps != st.lap {
		st.lap, st.incidents, st.offTrack = laps, inc, false
	}
	if r.has("PlayerTrackSurface") && r.i("PlayerTrackSurface") == 0 { // irsdk_TrkLoc: 0 = off track
		st.offTrack = true
	}
	if r.has("PlayerCarMyIncidentCount") {
		t.ValidLap, t.ValidKnown = inc <= st.incidents && !st.offTrack, true
	}
	if f := r.f("FuelLevel"); f > 0 && f < 500 {
		t.Fuel = f
	}
	if maxL, pct := atof(di.Str("DriverCarFuelMaxLtr")), atof(di.Str("DriverCarMaxFuelPct")); maxL > 1 && maxL < 500 {
		if pct <= 0 || pct > 1 {
			pct = 1
		}
		t.TankSize, t.TankKnown = maxL*pct, true
	}
	if air, road := r.f("AirTemp"), r.f("TrackTempCrew"); r.has("AirTemp") && air > -30 && air < 60 && road > -30 && road < 90 {
		t.AirTemp, t.RoadTemp, t.TempsKnown = air, road, true
	}
	if bb := r.f("dcBrakeBias"); bb > 0 && bb < 100 {
		t.BrakeBias, t.BiasKnown = bb, true
	}
	for _, e := range []struct {
		dst  *int
		vars []string
	}{{&t.TC, []string{"dcTractionControl"}}, {&t.ABS, []string{"dcABS"}}, {&t.Map, []string{"dcFuelMixture", "dcEngineMap"}}} {
		for _, name := range e.vars {
			if r.has(name) {
				if v := r.f(name); v >= 0 && v < 100 {
					*e.dst = int(math.Round(v))
					break
				}
			}
		}
	}
	if rem := r.f("SessionTimeRemain"); r.has("SessionTimeRemain") && rem > -10 && rem < 86400 {
		t.TimeLeftMs, t.TimeLeftKnown = rem*1000, true
	}
	if n := r.i("SessionLapsTotal"); n > 0 && n < 32767 {
		t.SessionLaps = n
	}
	if p := r.f("LapDistPct"); r.has("LapDistPct") && p >= 0 && p <= 1 {
		t.LapProgress, t.ProgressKnown = p, true
	}
	// the pit menu: fuel to add and the cold pressures to fit (kPa)
	if r.has("PitSvFuel") && r.has("PitSvLFP") {
		t.PitFuel = math.Max(0, r.f("PitSvFuel"))
		ok := true
		for i, n := range []string{"PitSvLFP", "PitSvRFP", "PitSvLRP", "PitSvRRP"} {
			p := r.f(n) * kPaToPsi
			if !(p >= 5 && p <= 60) {
				ok = false
			}
			t.PitPressures[i] = p
		}
		if t.PitMenuKnown = ok; !ok {
			t.PitPressures, t.PitFuel = [4]float64{}, 0
		}
	}
	speed := r.f("Speed") * 3.6
	if math.IsNaN(speed) || speed < 0 || speed > 500 {
		speed = 0
	}
	return acc.Sample{OK: true, Status: status, InPit: t.InPit, Speed: float32(speed), T: t}
}

// atof reads the number at the start of a session text value ("146.667", "0.750 kg" → 0.75); 0 when none.
func atof(s string) float64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// Live reports whether the player is driving.
func (g *Game) Live() game.LiveState { return g.live.Live() }

// Telemetry returns the latest live data snapshot (false when iRacing isn't running).
func (g *Game) Telemetry() (game.Telemetry, bool) { return g.live.Telemetry() }
