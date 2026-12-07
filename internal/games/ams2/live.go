package ams2

import (
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

const gravity = 9.80665

type liveState struct {
	badLayout string
	lastRead  time.Time // AMS2 ran at this read
	noBlock   time.Time // AMS2 ran without its block since then (zero = the block was there)
}

// snapshot reads the block consistently: AMS2 counts mSequenceNumber up when it starts and when it finishes
// writing, so an odd number, or one that changed during the copy, means a half-written block.
func snapshot(v *acc.View, buf []byte) bool {
	seq := make([]byte, 4)
	for try := 0; try < 5; try++ {
		if !v.ReadAt(seq, oSequence) {
			return false
		}
		before := gamekit.U32(seq, 0)
		if before%2 == 1 {
			time.Sleep(time.Millisecond)
			continue
		}
		if !v.ReadAt(buf, 0) {
			return false
		}
		if gamekit.U32(buf, oSequence) == before {
			return true
		}
	}
	return false
}

// fits checks the block's version (D-279).
func fits(b []byte) error {
	if v := gamekit.U32(b, oVersion); v < layoutVersion || v > layoutVersion+20 {
		return fmt.Errorf("shared memory version %d, SetupMan reads %d", v, layoutVersion)
	}
	return nil
}

// read takes one sample (once per second while AMS2 runs).
func (g *Game) read() acc.Sample {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	now := time.Now()
	g.lv.lastRead = now
	v, err := acc.OpenView(mapName, blockSize)
	var small *acc.TooSmallError
	if errors.As(err, &small) {
		err = fmt.Errorf("block of %d bytes, version 14 has %d", small.Have, blockSize)
	} else if err != nil {
		if g.lv.noBlock.IsZero() {
			g.lv.noBlock = now
		}
		return acc.Sample{Absent: true}
	}
	g.lv.noBlock = time.Time{}
	b := make([]byte, blockSize)
	if err == nil {
		defer v.Close()
		if !snapshot(v, b) {
			return acc.Sample{}
		}
		err = fits(b)
	}
	if err != nil {
		if g.lv.badLayout == "" {
			log.Printf("game AMS2: live data doesn't match SetupMan's layout (%v): not used", err)
		}
		g.lv.badLayout = err.Error()
		return acc.Sample{}
	}
	g.lv.badLayout = ""
	smp := parse(b)
	if smp.T.Car != "" {
		g.learnNames(smp.T.Car, carInfo{Name: text(b, oCarName), Class: text(b, oCarClassName)}, smp.T.Track, trackTitle(b))
		if !smp.T.Off {
			g.note(smp.T.Car, smp.T.Track, now)
		}
	}
	return smp
}

// LiveHint explains why no laps are recorded while AMS2 runs.
func (g *Game) LiveHint() string {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	now := time.Now()
	if now.Sub(g.lv.lastRead) > 15*time.Second {
		return ""
	}
	if g.lv.badLayout != "" {
		return "AMS2's live data has changed (probably a game update), so SetupMan records no laps or telemetry " +
			"until it is updated. Setups are still kept and versioned."
	}
	if !g.lv.noBlock.IsZero() && now.Sub(g.lv.noBlock) > 30*time.Second {
		return "AMS2 is running but shares no live data, so SetupMan records no laps or telemetry. In AMS2, set " +
			"Options → System → Shared Memory to \"Project CARS 2\"."
	}
	return ""
}

func f32(b []byte, o int) float64 { return gamekit.F32(b, o) }
func i32(b []byte, o int) int     { return gamekit.I32(b, o) }
func u32(b []byte, o int) int     { return int(gamekit.U32(b, o)) }

func text(b []byte, o int) string {
	s, _ := gamekit.CText(b, o, 64)
	return strings.TrimSpace(s)
}

// player is the offset of the player's ParticipantInfo (-1 = none).
func player(b []byte) int {
	i := i32(b, oViewedIndex)
	if i < 0 || i >= maxParticipants {
		return -1
	}
	return oParticipants + i*participantSize
}

func trackTitle(b []byte) string {
	loc, vari := text(b, oTransTrackLoc), text(b, oTransTrackVar)
	if loc == "" {
		loc, vari = text(b, oTrackLocation), text(b, oTrackVariation)
	}
	if loc == "" {
		return ""
	}
	if vari == "" {
		return loc
	}
	return loc + " – " + vari
}

// pressurePsi reads a tyre pressure: the header says PSI; other units are recognised by their size.
func pressurePsi(v float64) float64 {
	switch {
	case v > 80: // kPa
		return v * 0.1450377
	case v > 0 && v < 6: // bar
		return v * 14.50377
	}
	return v
}

// parse turns one reading into a sample.
func parse(b []byte) acc.Sample {
	t := game.Telemetry{TC: -1, ABS: -1, Map: -1}
	state := u32(b, oGameState)
	status := int32(2)
	switch state {
	case gameExited, gameFrontEnd, gameFrontReplay:
		t.Off = true
		return acc.Sample{OK: true, T: t}
	case gamePaused:
		status = 3
	case gameMenuTicking, gameRestarting, gameReplay:
		status = 1
	}
	pit := u32(b, oPitMode)
	t.InPit = pit == pitInPit || pit == pitInGarage || state == gameMenuTicking
	if pit == pitInGarage && status == 2 {
		status = 1 // the garage screen: not in the car (as LMU's monitor)
	}
	t.Live = status == 2
	switch u32(b, oSessionState) {
	case 1, 2:
		t.Session = "practice"
	case 3:
		t.Session = "qualifying"
	case 4, 5:
		t.Session = "race"
	case 6:
		t.Session = "hotlap"
	}
	t.Car = slug(text(b, oCarName))
	if loc := text(b, oTrackLocation); loc != "" {
		t.Track = trackID(loc, text(b, oTrackVariation))
	}
	if p := player(b); p >= 0 {
		if n := u32(b, p+pLapsComplete); n < 5000 {
			t.CompletedLaps = n
		}
		if length := f32(b, oTrackLength); length > 100 {
			if pr := f32(b, p+pLapDistance) / length; pr >= 0 && pr <= 1 {
				t.LapProgress, t.ProgressKnown = pr, true
			}
		}
	}
	if l := f32(b, oLastLapTime); l > 0 && l < 3600 {
		t.LastLapMs = int(math.Round(l * 1000))
	}
	if c := f32(b, oCurrentTime); c >= 0 && c < 3600 {
		t.CurrentLapMs, t.CurrentKnown = int(c*1000), true
	}
	t.InPitLane, t.PitLaneKnown = pit >= pitDrivingIn && pit <= pitDrivingOut, true
	t.ValidLap, t.ValidKnown = b[oLapInvalidated] == 0, true
	capacity := f32(b, oFuelCapacity)
	if capacity > 1 && capacity < 500 {
		t.TankSize, t.TankKnown = capacity, true
		if lvl := f32(b, oFuelLevel); lvl >= 0 && lvl <= 1.01 {
			t.Fuel = lvl * capacity
		}
	}
	if air, road := f32(b, oAmbientTemp), f32(b, oTrackTemp); air > -30 && air < 60 && road > -30 && road < 90 && (air != 0 || road != 0) {
		t.AirTemp, t.RoadTemp, t.TempsKnown = air, road, true
	}
	if v := i32(b, oTractionSetting); v >= 0 && v < 100 {
		t.TC = v
	}
	if v := i32(b, oAntiLockSetting); v >= 0 && v < 100 {
		t.ABS = v
	}
	// mBrakeBias: "0 … 1" without saying which axle; AMS2 shows the front share in the garage (rig check)
	if bb := f32(b, oBrakeBias); bb > 0 && bb < 1 {
		t.BrakeBias, t.BiasKnown = bb*100, true
	}
	ok := true
	for w := 0; w < 4; w++ {
		p := pressurePsi(f32(b, oAirPressure+4*w))
		ok = ok && p > 5 && p < 60
		t.Pressures[w] = p
		t.TyreTemps[w] = f32(b, oTyreTemp+4*w)
	}
	if t.PressuresKnown = ok; !ok {
		t.Pressures = [4]float64{}
	}
	if t.TyreTemps[0] > 0 && t.TyreTemps[0] < 300 {
		t.TyreTempsKnown = true
	} else {
		t.TyreTemps = [4]float64{}
	}
	comp, _ := gamekit.CText(b, oTyreCompound, tyreCompoundLength)
	if comp = strings.ToLower(comp); comp != "" {
		t.WetTyres, t.WetKnown = strings.Contains(comp, "wet") || strings.Contains(comp, "rain"), true
	}
	if mins := f32(b, oSessionDuration); mins > 0 {
		// CrewChief reads mEventTimeRemaining as seconds (the header says milliseconds)
		if rem := f32(b, oEventTimeLeft); rem >= -1 && rem < 86400 {
			t.TimeLeftMs, t.TimeLeftKnown = math.Max(0, rem)*1000, true
		}
	} else if n := u32(b, oLapsInEvent); n > 0 && n < 5000 {
		t.SessionLaps = n
	}
	speed := f32(b, oSpeed) * 3.6
	if math.IsNaN(speed) || speed < 0 || speed > 500 {
		speed = 0
	}
	return acc.Sample{OK: true, Status: status, InPit: t.InPit, Speed: float32(speed), T: t}
}

// Live reports whether the player is driving.
func (g *Game) Live() game.LiveState { return g.live.Live() }

// Telemetry returns the latest live data snapshot (false when AMS2 isn't running).
func (g *Game) Telemetry() (game.Telemetry, bool) { return g.live.Telemetry() }
