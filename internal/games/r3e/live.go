package r3e

import (
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

const (
	kPaToPsi = 0.1450377
	gravity  = 9.80665
)

// liveState is what the reader remembers between reads.
type liveState struct {
	badLayout string    // why the block doesn't fit SetupMan's layout ("" = it fits)
	lastRead  time.Time // RaceRoom ran at this read
	noBlock   time.Time // RaceRoom ran without its block since then (zero = the block was there)
	simTime   float64   // the game's clock at the last read (a clock that stands still is a pause)
}

// fits checks the block's own description against SetupMan's layout (D-279): the major version, the place of
// the driver list and the size of one driver's entry.
func fits(b []byte) error {
	if len(b) < 16 {
		return errors.New("block too small")
	}
	major, minor := gamekit.I32(b, s("version_major")), gamekit.I32(b, s("version_minor"))
	if major != versionMajor {
		return fmt.Errorf("version %d.%d, SetupMan reads %d.x", major, minor, versionMajor)
	}
	if off, size := gamekit.I32(b, s("all_drivers_offset")), gamekit.I32(b, s("driver_data_size")); off != s("num_cars") || size != driverDataT.Size {
		return fmt.Errorf("driver list at %d (size %d), SetupMan expects %d (size %d)", off, size, s("num_cars"), driverDataT.Size)
	}
	return nil
}

// read takes one sample (once per second while RaceRoom runs).
func (g *Game) read() acc.Sample {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	now := time.Now()
	g.lv.lastRead = now
	b, err := acc.ReadShared(mapName, readSize)
	var small *acc.TooSmallError
	if errors.As(err, &small) {
		err = fmt.Errorf("block of %d bytes", small.Have)
	} else if err != nil {
		if g.lv.noBlock.IsZero() {
			g.lv.noBlock = now
		}
		return acc.Sample{Absent: true}
	}
	g.lv.noBlock = time.Time{}
	if err == nil {
		err = fits(b)
	}
	if err != nil {
		if g.lv.badLayout == "" {
			log.Printf("game RaceRoom: live data doesn't match SetupMan's layout (%v): not used", err)
		}
		g.lv.badLayout = err.Error()
		return acc.Sample{}
	}
	g.lv.badLayout = ""
	return g.parse(b, &g.lv)
}

// LiveHint explains why no laps are recorded while RaceRoom runs.
func (g *Game) LiveHint() string {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	now := time.Now()
	if now.Sub(g.lv.lastRead) > 15*time.Second {
		return ""
	}
	if g.lv.badLayout != "" {
		return "RaceRoom's live data has changed (probably a game update), so SetupMan records no laps or telemetry " +
			"until it is updated. Setups are still kept and versioned."
	}
	return ""
}

func i(b []byte, name string) int      { return gamekit.I32(b, s(name)) }
func f(b []byte, name string) float64  { return gamekit.F32(b, s(name)) }
func pd(b []byte, name string) float64 { return gamekit.F64(b, p(name)) }

// wheel reads element w of a float array of 4 (front left, front right, rear left, rear right).
func wheel(b []byte, name string, w int) float64 { return gamekit.F32(b, s(name)+4*w) }

// tyreTemp is the mean of a tyre's three surface temperatures (left, centre, right), °C.
func tyreTemp(b []byte, w int) float64 {
	o := s("tire_temp") + w*tireTempT.Size + tireTempT.At("current_temp")
	return (gamekit.F32(b, o) + gamekit.F32(b, o+4) + gamekit.F32(b, o+8)) / 3
}

func brakeTemp(b []byte, w int) float64 {
	return gamekit.F32(b, s("brake_temp")+w*brakeTempT.Size+brakeTempT.At("current_temp"))
}

// carID is the player's car as setup file names write it (its name in RaceRoom's car list as a slug).
func (g *Game) carID(b []byte) string {
	model := gamekit.I32(b, vi("model_id"))
	if cat := g.catalog(); cat != nil {
		if c, ok := cat.Cars[strconv.Itoa(model)]; ok {
			return slug(c.Name)
		}
	}
	if model > 0 {
		return "model_" + strconv.Itoa(model)
	}
	return ""
}

func trackOf(b []byte) string {
	t, _ := gamekit.CText(b, s("track_name"), 64)
	l, _ := gamekit.CText(b, s("layout_name"), 64)
	if t == "" {
		return ""
	}
	return trackID(t, l)
}

// parse turns one reading into a sample.
func (g *Game) parse(b []byte, st *liveState) acc.Sample {
	t := game.Telemetry{TC: -1, ABS: -1, Map: -1}
	menus, paused, replay, garage := i(b, "game_in_menus") == 1, i(b, "game_paused") == 1, i(b, "game_in_replay") == 1, i(b, "game_player_in_garage") == 1
	session := i(b, "session_type")
	clock := pd(b, "game_simulation_time")
	moving := st.simTime != 0 && clock != st.simTime
	st.simTime = clock
	status := int32(2)
	switch {
	case replay:
		status = 1
	case menus && session < 0:
		t.Off = true
		return acc.Sample{OK: true, T: t}
	case menus || garage:
		status = 1 // the garage or the session's menu screens: in the pits, not driving
	case paused || !moving:
		status = 3
	}
	t.Live = status == 2
	switch session {
	case 0:
		t.Session = "practice"
	case 1:
		t.Session = "qualifying"
	case 2:
		t.Session = "race"
	case 3:
		t.Session = "warmup"
	}
	t.Car, t.Track = g.carID(b), trackOf(b)
	if n := i(b, "completed_laps"); n >= 0 && n < 5000 {
		t.CompletedLaps = n
	}
	if l := f(b, "lap_time_previous_self"); l > 0 && l < 3600 {
		t.LastLapMs = int(math.Round(l * 1000))
	}
	if c := f(b, "lap_time_current_self"); c >= 0 && c < 3600 {
		t.CurrentLapMs, t.CurrentKnown = int(c*1000), true
	}
	t.InPit = garage || menus || i(b, "pit_state") == 3
	if pl := i(b, "in_pitlane"); pl >= 0 {
		t.InPitLane, t.PitLaneKnown = pl == 1, true
	}
	if v := i(b, "current_lap_valid"); v >= 0 {
		t.ValidLap, t.ValidKnown = v == 1, true
	}
	if fuel := f(b, "fuel_left"); fuel >= 0 && fuel < 500 {
		t.Fuel = fuel
	}
	if c := f(b, "fuel_capacity"); c > 1 && c < 500 {
		t.TankSize, t.TankKnown = c, true
	}
	if v := i(b, "traction_control_setting"); v >= 0 && v < 100 {
		t.TC = v
	}
	if v := i(b, "abs_setting"); v >= 0 && v < 100 {
		t.ABS = v
	}
	if v := i(b, "engine_map_setting"); v >= 0 && v < 100 {
		t.Map = v
	}
	// RaceRoom gives the share of braking on the rear wheels (r3e.h); SetupMan shows the front, as the games do
	if bb := f(b, "brake_bias"); bb > 0 && bb < 1 {
		t.BrakeBias, t.BiasKnown = (1-bb)*100, true
	}
	ok := true
	for w := 0; w < 4; w++ {
		p := wheel(b, "tire_pressure", w)
		ok = ok && p > 50 && p < 500
		t.Pressures[w] = p * kPaToPsi
		t.TyreTemps[w] = tyreTemp(b, w)
	}
	if t.PressuresKnown = ok; !ok {
		t.Pressures = [4]float64{}
	}
	t.TyreTempsKnown = t.TyreTemps[0] > -50 && t.TyreTemps[0] < 300 && t.TyreTemps[0] != 0
	if !t.TyreTempsKnown {
		t.TyreTemps = [4]float64{}
	}
	if rem := f(b, "session_time_remaining"); rem >= 0 && rem < 86400 {
		t.TimeLeftMs, t.TimeLeftKnown = rem*1000, true
	}
	if n := i(b, "number_of_laps"); n > 0 && n < 5000 {
		t.SessionLaps = n
	}
	if fr := f(b, "lap_distance_fraction"); fr >= 0 && fr <= 1 {
		t.LapProgress, t.ProgressKnown = fr, true
	}
	speed := f(b, "car_speed") * 3.6
	if math.IsNaN(speed) || speed < 0 || speed > 500 {
		speed = 0
	}
	return acc.Sample{OK: true, Status: status, InPit: t.InPit, Speed: float32(speed), T: t}
}

// Live reports whether the player is driving.
func (g *Game) Live() game.LiveState { return g.live.Live() }

// Telemetry returns the latest live data snapshot (false when RaceRoom isn't running).
func (g *Game) Telemetry() (game.Telemetry, bool) { return g.live.Telemetry() }
