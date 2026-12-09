package lmu

import (
	"encoding/binary"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

// LMU's live data (D-263): the game's own shared memory block (layout.go), made by LMU with plugins
// enabled. It is read only while LMU's program runs (lmu.go): SimHub keeps the block open after the
// game has closed, frozen (D-266).
const mapName = "LMU_Data"

// rF2/LMU session numbers: 0 test day, 1–4 practice, 5–8 qualifying, 9 warm-up, 10–13 race.
func sessionName(n int) string {
	switch {
	case n >= 0 && n <= 4:
		return "practice"
	case n >= 5 && n <= 8:
		return "qualifying"
	case n == 9:
		return "warmup"
	case n >= 10 && n <= 13:
		return "race"
	}
	return ""
}

func le32(b []byte, o int) int { return int(int32(binary.LittleEndian.Uint32(b[o:]))) }
func le16(b []byte, o int) int { return int(int16(binary.LittleEndian.Uint16(b[o:]))) }
func f64(b []byte, o int) float64 {
	return math.Float64frombits(binary.LittleEndian.Uint64(b[o:]))
}
func f32(b []byte, o int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[o:])))
}

// text reads a zero-terminated text of at most n bytes.
func text(b []byte, o, n int) string {
	s := b[o : o+n]
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	return strings.TrimSpace(string(s))
}

// liveClock remembers the game clock between samples: a clock that stands still is a pause. It also
// remembers when the lap started, to time the laps LMU gives no time for (D-267).
type liveClock struct {
	et       float64
	laps     int     // laps completed at the previous sample
	lapStart float64 // the game clock when that lap began
	ownMs    int     // the last lap timed by SetupMan (0 = none)
	garage   bool    // the car was in the garage stall at the previous sample
	exitET   float64 // the game clock when the car last left the garage stall during this lap (0 = it didn't)
}

// lapTime gives the time of the lap just completed (ms): LMU's own when it gives one, else the time between
// the game's lap start times (exact), which LMU leaves out for an out-lap, a lap ending in the pit lane or an
// invalid lap (D-267). A lap that ends with a return to the garage (a reset) was cut short: no time. A lap
// that began in the garage is timed from leaving it: LMU starts the first lap of a session at clock 0, long
// before the car drives out (rig 2026-12-03: the out-lap was never recorded, D-275). now is the game clock.
func (c *liveClock) lapTime(laps int, start, gameLast float64, inGarage bool, now float64) int {
	if c.garage && !inGarage {
		c.exitET = now
	}
	c.garage = inGarage
	from := max(c.lapStart, c.exitET)
	switch {
	case laps == c.laps+1 && from > 0 && start-from > 10 && !inGarage:
		c.ownMs = int(math.Round((start - from) * 1000))
	case laps != c.laps:
		c.ownMs = 0
	}
	if laps != c.laps {
		c.exitET = 0
	}
	c.laps, c.lapStart = laps, start
	game := 0
	if gameLast > 0 && gameLast < 3600 {
		game = int(math.Round(gameLast * 1000)) // 92.456999… is LMU's 1:32.457
	}
	if c.ownMs > 0 && (game == 0 || math.Abs(float64(game-c.ownMs)) > 1000) {
		return c.ownMs // no time from the game, or still the one of an earlier lap
	}
	return game
}

// raw is what one block gives, before car and track are turned into SetupMan's names.
type raw struct {
	vehFile, model, vehName, track string
}

// parseLive turns one copy of the block into a sample.
func parseLive(b []byte, clock *liveClock) (acc.Sample, raw) {
	var r raw
	if len(b) < mapSize {
		return acc.Sample{}, r
	}
	info := offInfo
	n := le32(b, info+scoringInfoT.offset["mNumVehicles"])
	idx := int(b[offPlayerIdx])
	if b[offHasVehicle] != 1 || idx >= maxVehicles || n <= 0 || n > maxVehicles {
		// the main menu or a loading screen: running, no session
		*clock = liveClock{}
		return acc.Sample{OK: true, Status: 0, T: game.Telemetry{Off: true, TC: -1, ABS: -1, Map: -1}}, r
	}
	tel := offTelem + idx*telemT.size
	to := func(name string) int { return tel + telemT.offset[name] }
	var sc = -1 // the player's scoring entry
	for i := 0; i < n; i++ {
		if o := offVehScoring + i*vehScoringT.size; b[o+vehScoringT.offset["mIsPlayer"]] == 1 {
			sc = o
			break
		}
	}
	so := func(name string) int { return sc + vehScoringT.offset[name] }
	io := func(name string) int { return info + scoringInfoT.offset[name] }

	// Driving needs the game's own clock to move: a pause freezes it.
	et := f64(b, to("mElapsedTime"))
	moving := et != clock.et && clock.et != 0
	clock.et = et
	realtime := b[io("mInRealtime")] == 1
	status := int32(1) // the garage or the monitor
	if realtime {
		status = 3 // paused
		if moving {
			status = 2
		}
	}

	t := game.Telemetry{Live: status == 2, Session: sessionName(le32(b, io("mSession"))), TC: -1, ABS: -1, Map: -1}
	v := [3]float64{f64(b, to("mLocalVel")), f64(b, to("mLocalVel")+8), f64(b, to("mLocalVel")+16)}
	speed := math.Sqrt(v[0]*v[0]+v[1]*v[1]+v[2]*v[2]) * 3.6
	if math.IsNaN(speed) || speed > 500 {
		speed = 0
	}
	if sc >= 0 {
		if laps := le16(b, so("mTotalLaps")); laps >= 0 && laps < 5000 {
			t.CompletedLaps = laps
			t.LastLapMs = clock.lapTime(laps, f64(b, so("mLapStartET")), f64(b, so("mLastLapTime")), b[so("mInGarageStall")] == 1, et)
		}
		if s := f64(b, so("mTimeIntoLap")); s >= 0 && s < 3600 {
			t.CurrentLapMs, t.CurrentKnown = int(s*1000), true
		}
		t.InPit = b[so("mInGarageStall")] == 1 || b[so("mPitState")] == 3 // 3 = stopped in the pit box
		if p := b[so("mInPits")]; p <= 1 {
			t.InPitLane, t.PitLaneKnown = p == 1, true
		}
		if f := b[so("mCountLapFlag")]; f <= 2 {
			t.ValidLap, t.ValidKnown = f == 2, true // 2 = the lap and its time count
		}
		if total, d := f64(b, io("mLapDist")), f64(b, so("mLapDist")); total > 100 && d >= 0 && d <= total {
			t.LapProgress, t.ProgressKnown = d/total, true
		}
		r.vehFile, r.vehName = text(b, so("mVehFilename"), 32), text(b, so("mVehicleName"), 64)
	}
	if b[to("mLapInvalidated")] == 1 {
		t.ValidLap, t.ValidKnown = false, true
	}
	if f := f64(b, to("mFuel")); f > 0 && f < 500 {
		t.Fuel = f
	}
	if f := f64(b, to("mFuelCapacity")); f > 10 && f < 500 {
		t.TankSize, t.TankKnown = f, true
	}
	if air, road := f64(b, io("mAmbientTemp")), f64(b, io("mTrackTemp")); air > -30 && air < 60 && road > -30 && road < 80 && (air != 0 || road != 0) {
		t.AirTemp, t.RoadTemp, t.TempsKnown = air, road, true
	}
	if rear := f64(b, to("mRearBrakeBias")); rear > 0 && rear < 1 {
		t.BrakeBias, t.BiasKnown = (1-rear)*100, true // front share in %, as the game shows it
	}
	for _, e := range []struct {
		dst      *int
		val, max string
	}{{&t.TC, "mTC", "mTCMax"}, {&t.ABS, "mABS", "mABSMax"}, {&t.Map, "mMotorMap", "mMotorMapMax"}} {
		if v, m := int(b[to(e.val)]), int(b[to(e.max)]); m > 0 && v <= m {
			*e.dst = v
		}
	}
	// Tyres: pressure in kPa, temperatures in Kelvin.
	ok, okT := true, true
	for i := 0; i < 4; i++ {
		w := to("mWheels") + i*wheelT.size
		p := f64(b, w+wheelT.offset["mPressure"]) * 0.1450377
		if !(p >= 10 && p <= 50) {
			ok = false
		}
		c := f64(b, w+wheelT.offset["mTireCarcassTemperature"]) - 273.15
		if !(c >= 1 && c <= 200) {
			okT = false
		}
		t.Pressures[i], t.TyreTemps[i] = p, c
	}
	if t.PressuresKnown = ok; !ok {
		t.Pressures = [4]float64{}
	}
	if t.TyreTempsKnown = okT; !okT {
		t.TyreTemps = [4]float64{}
	}
	if fr, rr := text(b, to("mFrontTireCompoundName"), 18), text(b, to("mRearTireCompoundName"), 18); fr != "" && rr != "" {
		t.WetTyres, t.WetKnown = wetText(fr) && wetText(rr), true
	}
	if end, now := f64(b, io("mEndET")), f64(b, io("mCurrentET")); end > 0 && end < 200_000 && now >= 0 {
		t.TimeLeftMs, t.TimeLeftKnown = (end-now)*1000, true
	}
	if laps := le32(b, io("mMaxLaps")); laps > 0 && laps < 1000 {
		t.SessionLaps = laps
	}
	r.model = text(b, to("mVehicleModel"), 30)
	if r.vehName == "" {
		r.vehName = text(b, to("mVehicleName"), 64)
	}
	r.track = text(b, io("mTrackName"), 64)
	return acc.Sample{OK: true, Status: status, InPit: t.InPit, Speed: float32(speed), T: t}, r
}

// read takes one sample of the live data.
func (g *Game) read() acc.Sample {
	b, err := acc.ReadShared(mapName, mapSize)
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	now := time.Now()
	g.lastRead = now // read is called only while LMU's program runs
	var small *acc.TooSmallError
	switch {
	case errors.As(err, &small):
		// the block is there but smaller than the layout: changed by a game update, not plugins off (D-279)
		g.layoutBroken(small.Error())
		return acc.Sample{Absent: true}
	case err != nil:
		if msg := err.Error(); !errors.Is(err, syscall.Errno(2)) /* no block: plugins off */ && msg != g.readErr {
			log.Printf("game LMU: live data can't be read: %v", err)
			g.readErr = msg
		}
		return g.noLiveData(now)
	case !g.fresh(b):
		if !g.stale {
			log.Printf("game LMU: live data is left over from an earlier LMU (kept open by another program): not used")
		}
		g.stale = true
		return g.noLiveData(now)
	}
	g.stale, g.readErr, g.noBlock = false, "", time.Time{}
	if v := le32(b, offVersion); v != 0 && v != g.version {
		g.version = v
		if !checkedVersions[v] {
			log.Printf("game LMU: game version %d; SetupMan's layout of its live data was checked with versions 14200 and 15000, "+
				"so each read is checked before it is used", v)
		}
	}
	if err := blockFits(b); err != nil {
		// A mismatch can last a moment while a session loads; five reads in a row (about 10 s) mean the layout changed.
		if g.badReads++; g.badReads >= 5 {
			g.layoutBroken(err.Error())
			return acc.Sample{Absent: true}
		}
		return acc.Sample{}
	}
	if g.badReads >= 5 {
		log.Printf("game LMU: live data matches SetupMan's layout again")
	}
	g.badReads, g.badLayout = 0, ""
	s, r := parseLive(b, &g.clock)
	if s.OK && !s.T.Off {
		s.T.Car, s.T.Track = g.carFor(r), g.trackFor(r.track)
	}
	return s
}

// noLiveData: LMU runs without usable live data (plugins off, or a left-over block).
func (g *Game) noLiveData(now time.Time) acc.Sample {
	if g.noBlock.IsZero() {
		g.noBlock = now
	}
	return acc.Sample{Absent: true}
}

// layoutBroken: the block doesn't fit SetupMan's layout any more (a game update); logged once, shown as a notice.
func (g *Game) layoutBroken(why string) {
	if g.badLayout == "" {
		log.Printf("game LMU: live data does not match SetupMan's layout (game version %d): %s. Not used until SetupMan is updated", g.version, why)
	}
	g.badLayout = why
	g.noBlock = time.Time{}
}

// blockFits checks the player's parts of one copy of the block (check.go). Menus and loading screens
// have no player car: nothing to check.
func blockFits(b []byte) error {
	idx := int(b[offPlayerIdx])
	n := le32(b, offInfo+scoringInfoT.offset["mNumVehicles"])
	if b[offHasVehicle] != 1 || idx >= maxVehicles || n <= 0 || n > maxVehicles {
		return nil
	}
	var sc []byte
	for i := 0; i < n; i++ {
		if o := offVehScoring + i*vehScoringT.size; b[o+vehScoringT.offset["mIsPlayer"]] == 1 {
			sc = b[o : o+vehScoringT.size]
			break
		}
	}
	tel := offTelem + idx*telemT.size
	return layoutFits(b[tel:tel+telemT.size], b[offInfo:offInfo+scoringInfoT.size], sc)
}

var errStale = errors.New("LMU_Data left over from an earlier LMU")

// fresh reports whether the block was made by the LMU that runs now (D-272). SimHub keeps the block open
// after LMU closes (D-266), so a block exists even when the LMU now running has plugins off. LMU writes its
// window into the block: a left-over block names a window that is gone. A session clock that moves counts
// as fresh too. Once a block was found fresh, it stays fresh while that LMU runs: LMU can replace its window
// (switching to full screen in the menus) and the menus' clock stands still (code review 2026-12-06). A
// block without a window or game version was made by another program and holds nothing.
func (g *Game) fresh(b []byte) bool {
	if len(b) < mapSize {
		return false
	}
	et := f64(b, offInfo+scoringInfoT.offset["mCurrentET"])
	moved := g.blockET != 0 && et != g.blockET
	g.blockET = et
	hwnd := binary.LittleEndian.Uint64(b[offAppWindow:])
	if moved || (hwnd != 0 && gamekit.WindowOf(uintptr(hwnd), exe)) {
		if hwnd != g.liveHwnd || g.liveStart.IsZero() {
			g.liveHwnd, g.liveStart = hwnd, g.lmuStart(true)
		}
		return true
	}
	if !g.liveStart.IsZero() && g.lmuStart(false).Equal(g.liveStart) {
		return true // the same LMU run whose block was live
	}
	return hwnd == 0 && le32(b, offVersion) != 0
}

// lmuStart is when the LMU now running started (zero = not known). Looked up again at most every 30 s
// unless now is set.
func (g *Game) lmuStart(now bool) time.Time {
	if now || time.Since(g.startCheck) > 30*time.Second {
		g.startAt, _ = gamekit.StartedAt(exe)
		g.startCheck = time.Now()
	}
	return g.startAt
}

// Live reports whether the player is driving.
func (g *Game) Live() game.LiveState { return g.live.Live() }

// LiveHint: LMU has run for a while without its shared memory, which it makes only with plugins enabled
// (D-272). Laps and telemetry can't be recorded then. The block is looked for every few seconds while LMU
// runs; a read longer ago than that means LMU has closed.
func (g *Game) LiveHint() string {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	now := time.Now()
	if g.badLayout != "" && now.Sub(g.lastRead) <= 15*time.Second {
		return "LMU's live data has changed (probably a game update), so SetupMan records no laps or telemetry " +
			"until it is updated. Setups can still be viewed and changed."
	}
	if g.noBlock.IsZero() || now.Sub(g.lastRead) > 15*time.Second || now.Sub(g.noBlock) < 30*time.Second {
		return ""
	}
	return "LMU is running but shares no live data, so SetupMan records no laps or telemetry. In LMU, enable " +
		"Settings → Gameplay → Enable Plugins, then restart LMU."
}

// Telemetry returns the latest live data snapshot, for recording laps (false when LMU isn't running).
func (g *Game) Telemetry() (game.Telemetry, bool) { return g.live.Telemetry() }

// plain reduces a name to its lower-case letters and digits.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return -1
	}, s)
}

// carFor gives the car of the live data as SetupMan's car ids name it (the //VEH folder in the setups):
// the .veh file a setup was saved with, else the car whose name the game's model text contains
// ("Porsche 911 GT3 R LMGT3" → "Porsche 911 GT3 R"), else the game's own text.
func (g *Game) carFor(r raw) string {
	if id := g.knownCar(r.vehFile, r.model, r.vehName); id != "" {
		return id
	}
	if r.model != "" {
		return r.model
	}
	return r.vehName
}

// knownCar finds a car of the setups for the live data's texts ("" = none fits).
func (g *Game) knownCar(vehFile string, names ...string) string {
	if vehFile != "" {
		if id, ok := g.vehs.Load(strings.ToLower(filepath.Base(vehFile))); ok {
			return id.(string)
		}
	}
	best, bestLen := "", 0
	g.cars.Range(func(k, v any) bool {
		id, c := k.(string), v.(game.Car)
		for _, n := range names {
			pn := plain(n)
			if pn == "" {
				continue
			}
			for _, cand := range []string{plain(id), plain(c.Name)} {
				if len(cand) >= 4 && strings.Contains(pn, cand) && len(cand) > bestLen {
					best, bestLen = id, len(cand)
				}
			}
		}
		return true
	})
	return best
}

// SameCar: a car recorded under the game's live text before it had a setup is the setup's car (D-231).
func (g *Game) SameCar(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	return strings.EqualFold(g.knownCar(a, a), b) || strings.EqualFold(g.knownCar(b, b), a)
}

// trackFor gives the track folder of the setups for the live data's track name: the folder with the
// same letters, or with the same readable name; else the game's own name.
func (g *Game) trackFor(name string) string {
	for _, f := range g.trackFolders() {
		if plain(f) == plain(name) || trackName(f) == trackName(name) {
			return f
		}
	}
	return name
}

// trackFolders are the track folders LMU has made in its Settings folder; looked up again at most every
// 30 s (they only change when a setup for a new track is saved).
func (g *Game) trackFolders() []string {
	g.namesMu.Lock()
	defer g.namesMu.Unlock()
	if time.Since(g.namesAt) < 30*time.Second {
		return g.tracks
	}
	g.namesAt, g.tracks = time.Now(), nil
	dir := g.Detect().Folder
	if dir == "" {
		return nil
	}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.IsDir() {
			g.tracks = append(g.tracks, e.Name())
		}
	}
	return g.tracks
}
