package library

// Recording laps per setup version (spec D-44, D-48). Every live-check tick the game's
// telemetry snapshot is fed to a small state machine that notices completed laps.
// Nothing here writes to a game folder.

import (
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"setupman/internal/game"
	"setupman/internal/history"
	"setupman/internal/lastopened"
	"setupman/internal/naming"
	"setupman/internal/store"
)

// recorder follows one game's current session.
type recorder struct {
	sessionID       int64
	began           time.Time // when this session was first seen
	car, track      string
	kind            string
	lastLaps        int
	setupID         int64
	versionID       int64
	setupName       string
	lapStartFuel    float64
	lapPit          bool // the lap touched the pit lane / pit box (out-lap, in-lap, stop)
	lapFromPits     bool // the lap began in the pits or the garage (an out-lap, D-276)
	lapInvalid      bool
	airSum, roadSum float64
	tempN           int
	pSum            [4]float64 // hot tyre pressures summed over the lap, outside the pits (D-124)
	pN              int
	ttSum           [4]float64 // tyre temperatures summed over the lap, outside the pits (D-189)
	ttN             int
	wet             bool // rain tyres fitted
	maxStintMs      int  // the server's stint limit: the highest "stint time left" seen (D-125)
	wasInPits       bool
	laps            int
	// The game restarts its lap clock without counting a lap when the car crosses the line on its
	// way out of the pit box, or after a return to the garage (rig 2026-11-24, Imola). The lap
	// then starts there: lapClock is the clock last read, restartAt when it went back (zero = not)
	// with the fuel and pit state then, lastLapAt when the game last counted a lap.
	lapClock    int
	clockKnown  bool
	restartAt   time.Time
	restartFuel float64
	restartPit  bool
	lastLapAt   time.Time
	// matchPending: look for the driven setup as soon as the car is out of the pits with real
	// values. When a session loads, ACC first reports placeholders (0 L fuel, ABS 5, map 2;
	// rig test 2026-11-20), and the setup can still be changed in the pit box.
	matchPending bool
	// manual setup select (D-149): every setup in the folder for this car and track, and the
	// equally likely ones when SetupMan isn't sure
	choices   []Choice
	shortlist []Choice
	// the latest air and track temperature of the session, for naming saves made in the game's
	// menus (the setup screen reports no live session, rig log 2026-11-21)
	lastAir, lastRoad float64
	hasTemps          bool
	// recognising in the pits before the first lap (D-152): the laps done when the session
	// started, and the values last compared there
	startLaps int
	pitKey    string
	// setup per stint (D-177): when the current stint began (session start or leaving the pits),
	// whether the setup was picked by hand, and the car's setup values then (setupKey). A setup
	// picked by hand stays until those values change (another setup loaded in the pits).
	stintStart time.Time
	manual     bool
	setKey     string // the car's setupKey when the current setup was set (by SetupMan or by hand)
	lastKey    string
	// leaving a server (D-177): when the game went back to its main menu
	offSince time.Time
	// tyre advice (D-182): the cold pressures of the tyres on the car (from the first reading of the
	// session, or the pressures fitted at a stop), since when, and the hot average of the last lap
	coldBase  [4]float64
	coldKnown bool
	coldSince time.Time
	lastHot   [4]float64
	hotKnown  bool
	// the setup driven has telemetry laps 0: the game saves no telemetry of these laps (D-206)
	noTele bool
	// laps stored since lap video last looked (D-287), at most a few
	newLaps []videoLap
	// the game's default setup is driven: none of the user's setups fits and the game opened no setup file
	// (D-329); noDefault: the user chose the setup of this session, SetupMan doesn't say "default" again
	isDefault, noDefault bool
}

// Choice is one setup offered in manual setup select.
type Choice struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Track: the readable track of a setup made for another track (Q-AC1), "" for this track
	Track string `json:"track,omitempty"`
}

// Recording describes what is being recorded right now (for the top bar).
type Recording struct {
	Active    bool   `json:"active"`
	SessionID int64  `json:"sessionId,omitempty"`
	Game      string `json:"game,omitempty"`
	Car       string `json:"car,omitempty"`
	Track     string `json:"track,omitempty"`
	SetupID   int64  `json:"setupId,omitempty"`
	SetupName string `json:"setupName,omitempty"`
	Laps      int    `json:"laps"`
	// manual setup select (D-149): Likely = the equally likely setups when SetupMan isn't sure,
	// Choices = every setup in the folder for this car and track
	Likely  []Choice `json:"likely,omitempty"`
	Choices []Choice `json:"choices,omitempty"`
	// for Race prep (D-151): the session's kind and latest air and track temperature
	Kind     string  `json:"kind,omitempty"`
	Air      float64 `json:"air,omitempty"`
	Road     float64 `json:"road,omitempty"`
	HasTemps bool    `json:"hasTemps,omitempty"`
	// NoTelemetry: the setup driven has telemetry laps 0, so the game saves no telemetry (warning, D-206)
	NoTelemetry bool `json:"noTelemetry,omitempty"`
	// DefaultSetup: none of the user's setups fits, the game's default setup is driven (D-329)
	DefaultSetup bool `json:"defaultSetup,omitempty"`
}

// Recording returns the current recording state.
func (l *Library) Recording() Recording {
	l.recMu.Lock()
	defer l.recMu.Unlock()
	for id, r := range l.recs {
		if r != nil && r.sessionID != 0 {
			rec := Recording{Active: true, SessionID: r.sessionID, Game: id, Car: r.car, Track: r.track, SetupID: r.setupID, SetupName: r.setupName, Laps: r.laps,
				Choices: append([]Choice(nil), r.choices...), Kind: r.kind, Air: r.lastAir, Road: r.lastRoad, HasTemps: r.hasTemps, NoTelemetry: r.noTele,
				DefaultSetup: r.setupID == 0 && r.isDefault}
			if r.setupID == 0 {
				rec.Likely = append([]Choice(nil), r.shortlist...)
			}
			return rec
		}
	}
	return Recording{}
}

// recordTick feeds the telemetry of every visible game into its recorder.
func (l *Library) recordTick() {
	if l.db == nil || l.NoLive {
		return
	}
	for _, g := range l.games {
		src, ok := g.(game.TelemetrySource)
		if !ok || !l.isVisible(g.ID()) {
			continue
		}
		t, running := src.Telemetry()
		at := time.Now()
		if !t.ReadAt.IsZero() && t.ReadAt.Before(at) {
			at = t.ReadAt // the reading, not this moment: lap starts in a video are placed by it (D-305)
		}
		l.feedTelemetry(g, t, running)
		l.videoFeed(g, t, running, at) // lap video (D-287)
	}
}

func inPits(t game.Telemetry) bool { return t.InPit || (t.PitLaneKnown && t.InPitLane) }

// pitKey sums up the values setup recognition compares: fuel in whole litres (it drops while
// driving down the pit lane; rig log 2026-11-21: 14.0 then 13.9 L looked twice), not the tyre
// pressures (they change as the tyres warm up).
func pitKey(t game.Telemetry) string {
	return fmt.Sprintf("%.0f|%d|%d|%d|%v|%.1f %.1f %.1f %.1f|%.0f|%s %v", t.Fuel, t.TC, t.ABS, t.Map, t.PitMenuKnown,
		t.PitPressures[0], t.PitPressures[1], t.PitPressures[2], t.PitPressures[3], t.PitFuel, t.SetupName, t.SetupChanged)
}

// noteColdPressures keeps the cold pressures of the tyres on the car, the base of the tyre advice
// (D-182; owner 2026-11-24: the advice moved while the pit menu was changed, so one click became
// two). The first reading of a session is cold. Leaving the pits, the tyres are new when the car's
// pressures equal the pit menu's (they were fitted at those) or are clearly below the last lap's hot
// average (cold again, e.g. after the garage); otherwise the tyres stayed on and the base stays.
func (l *Library) noteColdPressures(r *recorder, t game.Telemetry, leaving bool) {
	if !t.PressuresKnown {
		return
	}
	if !r.coldKnown {
		r.coldBase, r.coldKnown, r.coldSince = round4(t.Pressures), true, time.Now()
		return
	}
	if !leaving {
		return
	}
	menu := t.PitMenuKnown
	for w := 0; menu && w < 4; w++ {
		menu = math.Abs(t.Pressures[w]-t.PitPressures[w]) <= 0.3
	}
	cooler := false
	if r.hotKnown {
		cooler = (r.lastHot[0]+r.lastHot[1]+r.lastHot[2]+r.lastHot[3])-(t.Pressures[0]+t.Pressures[1]+t.Pressures[2]+t.Pressures[3]) > 4*0.8
	}
	switch {
	case menu:
		r.coldBase, r.coldSince = round4(t.PitPressures), time.Now()
	case cooler:
		r.coldBase, r.coldSince = round4(t.Pressures), time.Now()
	}
}

func round4(p [4]float64) [4]float64 {
	for i := range p {
		p[i] = math.Round(p[i]*10) / 10
	}
	return p
}

// resumeMaxAge: how old a session may be to continue it after SetupMan restarted (A-5).
const resumeMaxAge = 6 * time.Hour

// resumeSession continues the newest recorded session when SetupMan was restarted during it (A-5;
// rig 2026-11-23: a restart at 19:29 split one practice in two). Only for the first session SetupMan
// sees after it started, and only when that session has the same car, track and kind, began after
// the game started (the same run of the game) and is at most a few hours old. Its laps, setup and
// extra log carry on.
func (l *Library) resumeSession(g game.Game, t game.Telemetry) *recorder {
	id := g.ID()
	if l.resumeTried == nil {
		l.resumeTried = map[string]bool{}
	}
	if l.resumeTried[id] {
		return nil
	}
	l.resumeTried[id] = true
	start := gameStart(g)
	s, err := l.db.LatestSession(id)
	if err != nil || s == nil || start.IsZero() || !s.StartedAt.After(start) || time.Since(s.StartedAt) > resumeMaxAge ||
		!strings.EqualFold(s.Car, t.Car) || !strings.EqualFold(s.Track, t.Track) || s.Kind != t.Session {
		return nil
	}
	laps, _ := l.db.LapsForSession(s.ID)
	r := &recorder{sessionID: s.ID, car: s.Car, track: strings.ToLower(s.Track), kind: s.Kind, lastLaps: t.CompletedLaps,
		lapStartFuel: t.Fuel, lapPit: !t.Stage, lapFromPits: !t.Stage, wasInPits: inPits(t), matchPending: true, startLaps: t.CompletedLaps,
		stintStart: time.Now(), laps: len(laps), setupID: s.SetupID, versionID: s.VersionID, manual: s.Match == "manual",
		isDefault: s.Match == "default", noDefault: s.Match == "manual",
		// the car's values now count as the ones of the kept setup, so a setup picked by hand still
		// gives way once another setup is loaded (D-177); unknown yet ("") is filled in later
		setKey: setupKey(t), lastKey: setupKey(t)}
	if s.SetupID != 0 {
		if st, _ := l.db.Setup(s.SetupID); st != nil {
			r.setupName = st.Name
		}
	}
	log.Printf("rec %s: session %d continues (SetupMan was restarted during it), %d laps so far", id, s.ID, len(laps))
	l.startExtraResume(g, s.ID)
	return r
}

// setupKey sums up the values that come from the loaded setup and that the driver rarely changes
// on track: the pit menu (its tyre pressures and fuel come from the setup's pit strategy). When
// they change, another setup was loaded (rig 2026-11-23: 2727 swapped for 3040 in the pits).
func setupKey(t game.Telemetry) string {
	if !t.PitMenuKnown {
		return ""
	}
	return fmt.Sprintf("%.1f %.1f %.1f %.1f|%.0f", t.PitPressures[0], t.PitPressures[1], t.PitPressures[2], t.PitPressures[3], t.PitFuel)
}

// offGrace: how long the game must stay in its main menu before the session counts as ended
// (a loading screen can report "off" for a moment).
var offGrace = 5 * time.Second

// prevSessionWindow: how recent the previous session must be for its setup to break a tie (D-180).
const prevSessionWindow = 4 * time.Hour

// feedTelemetry advances the recorder of one game with one snapshot.
func (l *Library) feedTelemetry(g game.Game, t game.Telemetry, running bool) {
	l.recMu.Lock()
	defer l.recMu.Unlock()
	id := g.ID()
	r := l.recs[id]
	changed := false
	defer func() {
		if changed {
			l.publish(Event{Type: "recording"})
		}
	}()

	if !running {
		if r != nil {
			l.recs[id], changed = nil, true // game closed: the session ended
			l.stopExtra(id)
		}
		return
	}
	if t.Off {
		// Back in the game's main menu (left the server or the session): the session ended (D-177).
		if r != nil {
			if r.offSince.IsZero() {
				r.offSince = time.Now()
			} else if time.Since(r.offSince) >= offGrace {
				log.Printf("rec %s: session ended (back in the main menu)", g.ID())
				l.recs[id], changed = nil, true
				l.stopExtra(id)
			}
		}
		return
	}
	if r != nil {
		r.offSince = time.Time{}
	}
	if !t.Live || t.Car == "" || t.Track == "" {
		return // pause, replay, setup screens: keep the session as it is
	}

	newSession := r == nil || !strings.EqualFold(r.car, t.Car) || !strings.EqualFold(r.track, t.Track) ||
		r.kind != t.Session || t.CompletedLaps < r.lastLaps
	if newSession && r == nil {
		if rr := l.resumeSession(g, t); rr != nil {
			r, newSession = rr, false
			l.recs[id], changed = r, true
		}
	}
	if newSession && r != nil && r.laps == 0 && !r.began.IsZero() && time.Since(r.began) < sessionSettle &&
		strings.EqualFold(r.car, t.Car) && strings.EqualFold(r.track, t.Track) && r.kind == t.Session {
		// The game named the new session a moment before it reset its lap counter (AC, rig 2026-11-28:
		// a race that began with "6 laps done" was followed by a second one 2 s later): the same session.
		r.lastLaps, r.startLaps, r.lapStartFuel = t.CompletedLaps, t.CompletedLaps, t.Fuel
		r.matchPending, r.pitKey, newSession = true, "", false
	}
	if newSession {
		s := &store.Session{Game: id, Car: t.Car, Track: strings.ToLower(t.Track), Kind: t.Session}
		if err := l.db.InsertSession(s); err != nil {
			log.Printf("recording: %v", err)
			return
		}
		r = &recorder{sessionID: s.ID, car: t.Car, track: strings.ToLower(t.Track), kind: t.Session, lastLaps: t.CompletedLaps,
			lapStartFuel: t.Fuel, lapPit: !t.Stage, lapFromPits: !t.Stage, wasInPits: inPits(t)}
		r.matchPending = true
		r.startLaps = t.CompletedLaps
		r.stintStart = time.Now()
		r.began = r.stintStart
		l.recs[id], changed = r, true
		logSession(g, t)
		l.startExtra(g, s.ID) // extra telemetry log for this session (D-162)
	}

	// Leaving the pits: the setup may have been changed there, so look again.
	if r.wasInPits && !inPits(t) {
		logPits(g, t, false)
		// Once a race is under way the setup can't be swapped (a stop changes only the pit strategy
		// items) and the fuel added fits no setup: keep the known setup there (D-177).
		r.matchPending = r.setupID == 0 || r.kind != "race" || t.CompletedLaps == r.startLaps
		r.stintStart = time.Now() // a new stint: its laps may be driven with another setup (D-177)
	} else if !r.wasInPits && inPits(t) {
		logPits(g, t, true)
	}
	l.noteColdPressures(r, t, r.wasInPits && !inPits(t))
	r.wasInPits = inPits(t)
	if k := setupKey(t); k != "" {
		r.lastKey = k
		if r.setKey == "" && r.setupID != 0 {
			// the setup was set before the car's values were known (picked by hand early, or kept
			// after a restart): these are its values, so a later change shows another setup (D-177)
			r.setKey = k
		}
	}
	if r.matchPending && (t.Fuel > 0 || t.Stage) && !inPits(t) { // AC Rally reports no fuel
		r.matchPending = false
		l.matchSetup(g, r, t)
		l.noteTelemetryLaps(id, r)
		changed = true
	} else if inPits(t) && t.Fuel > 0 && t.CompletedLaps == r.startLaps {
		// Before the first lap, look already in the pit box and pit lane (user, rig 2026-11-21:
		// "Would be handy to do it while still in pitlane"), again whenever the car's values change
		// (a setup loaded in the pit box); leaving the pits looks once more.
		if key := pitKey(t); key != r.pitKey {
			r.pitKey = key
			l.matchSetup(g, r, t)
			l.noteTelemetryLaps(id, r)
			changed = true
		}
	}
	if inPits(t) && t.Fuel > 0 && t.CompletedLaps == r.startLaps && r.laps == 0 {
		// Before the first lap the fuel in the pits is what that lap starts with: AC first reports a
		// default 30 L, and the setup can still change it (rig 2026-11-28: "fuel used 22.43 L").
		r.lapStartFuel = t.Fuel
	}
	if r.lapStartFuel <= 0 && t.Fuel > 0 {
		r.lapStartFuel = t.Fuel // the first real fuel reading of the session (placeholders read 0 L)
	}

	if inPits(t) {
		r.lapPit = true
	}
	if t.ValidKnown && !t.ValidLap {
		r.lapInvalid = true
	}
	if t.TempsKnown {
		r.airSum, r.roadSum, r.tempN = r.airSum+t.AirTemp, r.roadSum+t.RoadTemp, r.tempN+1
		r.lastAir, r.lastRoad, r.hasTemps = t.AirTemp, t.RoadTemp, true
	}
	if t.PressuresKnown && !inPits(t) {
		for i, v := range t.Pressures {
			r.pSum[i] += v
		}
		r.pN++
	}
	if t.TyreTempsKnown && !inPits(t) {
		for i, v := range t.TyreTemps {
			r.ttSum[i] += v
		}
		r.ttN++
	}
	if t.WetKnown {
		r.wet = t.WetTyres
	}
	if t.StintKnown && t.StintLeftMs > r.maxStintMs {
		r.maxStintMs = t.StintLeftMs
	}

	if t.CurrentKnown {
		if r.clockKnown && r.lapClock > t.CurrentLapMs+1000 && t.CompletedLaps == r.lastLaps && time.Since(r.lastLapAt) > lapRestartWait {
			r.restartAt, r.restartFuel, r.restartPit = time.Now(), t.Fuel, inPits(t)
		}
		r.lapClock, r.clockKnown = t.CurrentLapMs, true
	}

	if t.CompletedLaps > r.lastLaps && t.LastLapMs > 0 {
		lap := &store.Lap{SessionID: r.sessionID, SetupID: r.setupID, VersionID: r.versionID, LapMs: t.LastLapMs,
			Valid: !r.lapInvalid, Pit: r.lapPit || t.CompletedLaps-r.lastLaps > 1, FuelEnd: max(0, t.Fuel),
			Pits: lapPits(r.lapFromPits, inPits(t), r.lapPit)}
		if used := r.lapStartFuel - t.Fuel; used > 0 && used < 30 {
			lap.FuelUsed = used // a refuelled lap (negative) or a jump is left unknown
		}
		if r.tempN > 0 {
			lap.Air, lap.Road, lap.HasTemps = r.airSum/float64(r.tempN), r.roadSum/float64(r.tempN), true
		}
		if r.pN > 0 {
			for i := range r.pSum {
				lap.Pressures[i] = r.pSum[i] / float64(r.pN)
			}
			lap.HasPressures = true
			r.lastHot, r.hotKnown = lap.Pressures, true
		}
		if r.ttN > 0 {
			for i := range r.ttSum {
				lap.TyreTemps[i] = r.ttSum[i] / float64(r.ttN)
			}
			lap.HasTyreTemps = true
		}
		lap.Wet = r.wet
		if err := l.db.InsertLap(lap); err != nil {
			log.Printf("recording a lap: %v", err)
		} else {
			if len(r.newLaps) >= 8 {
				r.newLaps = r.newLaps[1:]
			}
			vl := videoLap{id: lap.ID, ms: lap.LapMs}
			if end := t.LapEndAt; !end.IsZero() && time.Since(end) < 10*time.Second { // the game timed the line crossing (D-305)
				vl.start = end.Add(-time.Duration(lap.LapMs) * time.Millisecond)
			}
			r.newLaps = append(r.newLaps, vl)
		}
		logLap(g, t.CompletedLaps, lap, t)
		r.laps++
		changed = true
		// Start the next lap. Crossing the line in the pit lane makes the next lap an out-lap.
		r.lastLaps, r.lapStartFuel = t.CompletedLaps, t.Fuel
		r.startLap(inPits(t))
		r.restartAt, r.lastLapAt = time.Time{}, time.Now()
	} else if t.CompletedLaps > r.lastLaps {
		// a lap counted without a time (not recorded): the next lap still starts here, without the
		// pit or invalid mark of this one (LMU's out-lap marked the lap after it, D-267)
		r.lastLaps, r.lapStartFuel = t.CompletedLaps, t.Fuel
		r.startLap(inPits(t))
		r.restartAt, r.lastLapAt = time.Time{}, time.Now()
	} else if !r.restartAt.IsZero() && time.Since(r.restartAt) >= lapRestartWait {
		// the lap clock went back and the game counted no lap: what came before belongs to no
		// lap (out-lap from the pit box, return to the garage), the lap starts at the restart
		log.Printf("rec %s: lap clock restarted without a counted lap (fuel %.1f L, pits %v): the lap starts there", g.ID(), r.restartFuel, r.restartPit)
		r.lapStartFuel = r.restartFuel
		r.startLap(r.restartPit || inPits(t))
		r.restartAt = time.Time{}
	}
}

// sessionSettle: how long a new session may take to settle (lap counter reset) and still be the same one.
const sessionSettle = 10 * time.Second

// lapRestartWait: how long after the lap clock went back the game may still count the lap (it
// restarts the clock a reading or two before it counts; SetupMan reads every 2 seconds).
var lapRestartWait = 5 * time.Second

// startLap clears what is gathered per lap; pit: the lap starts in the pit lane or box.
func (r *recorder) startLap(pit bool) {
	r.lapInvalid, r.lapPit, r.lapFromPits = false, pit, pit
	r.airSum, r.roadSum, r.tempN = 0, 0, 0
	r.pSum, r.pN = [4]float64{}, 0
	r.ttSum, r.ttN = [4]float64{}, 0
}

// lapPits names where a lap began and ended (D-276): in the pits or garage at the start (an out-lap), in the
// pit lane at the line (an in-lap), both, or through the pit lane in between (a stop where the line lies
// outside the pit lane). The session page splits the stints with it.
func lapPits(fromPits, endsInPits, touched bool) string {
	switch {
	case fromPits && endsInPits:
		return "outin"
	case fromPits:
		return "out"
	case endsInPits:
		return "in"
	case touched:
		return "stop"
	}
	return "none"
}

// matchSetup works out the setup being driven among the setups in the game folder for this car
// and track (the user can correct it per session). First choice (D-147): the setup file the game
// opened last since it started. When the game opened several at once, the values the car reports
// (fuel, TC, ABS, map) decide among those; when it opened none (or Windows doesn't record it),
// the values decide among all.
func (l *Library) matchSetup(g game.Game, r *recorder, t game.Telemetry) {
	m, _ := g.(game.SetupMatcher)
	setups, err := l.setupsAt(g.ID(), r.car, r.track)
	if err != nil {
		return
	}
	// Setups made for another track (Q-AC1; rig 2026-11-28: a Road Atlanta setup driven at Most): when
	// the folder has none for this track, the car's setups of every other track; AC's setups for any
	// track always. Only the file the game opened, or the user, decides for them: the values of
	// another track's setups say little.
	homeSetups := len(setups)
	setups = append(setups, l.otherTrackSetups(g, r, setups)...)
	trackOf := map[int64]string{}
	for _, s := range setups[homeSetups:] {
		_, trackOf[s.ID] = l.readableNames(g.ID(), s.Car, s.Track)
	}
	root := l.folderOf(g.ID())
	var ids, versions []int64
	var names, paths, rels []string
	var contents [][]byte
	for _, s := range setups {
		if s.RelPath == "" {
			continue
		}
		vid := s.DiskVersionID
		v, err := l.db.Version(vid)
		if vid == 0 || err != nil || v == nil {
			if v, err = l.db.LatestVersion(s.ID); err != nil || v == nil {
				continue
			}
		}
		ids, versions, names, contents = append(ids, s.ID), append(versions, v.ID), append(names, s.Name), append(contents, v.Content)
		p := ""
		if root != "" {
			p = filepath.Join(root, filepath.FromSlash(s.RelPath))
		}
		paths, rels = append(paths, p), append(rels, s.RelPath)
	}

	// the air temperature each setup was made for, from its name (D-181)
	rules := l.Settings().TempRules
	airs := make([]float64, len(names))
	for k, n := range names {
		if lo, hi, ok := naming.ParseWith(n, rules).TempFor("air"); ok {
			airs[k] = float64(lo+hi) / 2
		}
	}
	tm, _ := g.(game.SetupTempMatcher)
	byValues := func(among []int) []int { // the best-fitting indexes into ids
		if m == nil || len(among) == 0 {
			return nil
		}
		sub := make([][]byte, len(among))
		subAir := make([]float64, len(among))
		for k, i := range among {
			sub[k], subAir[k] = contents[i], airs[i]
		}
		found := []int(nil)
		if tm != nil {
			found = tm.MatchSetupTemps(t, sub, subAir)
		} else {
			found = m.MatchSetup(t, sub)
		}
		var out []int
		for _, k := range found {
			if k >= 0 && k < len(among) {
				out = append(out, among[k])
			}
		}
		return out
	}
	var all []int // this track's setups
	for i := range ids {
		if _, other := trackOf[ids[i]]; !other {
			all = append(all, i)
		}
	}

	// The choices for manual setup select: every setup in the folder for this car and track.
	r.choices = r.choices[:0]
	for k := range ids {
		r.choices = append(r.choices, Choice{ID: ids[k], Name: names[k], Track: trackOf[ids[k]]})
	}
	sort.SliceStable(r.choices, func(a, b int) bool { // this track first, then per track
		x, y := r.choices[a], r.choices[b]
		if x.Track != y.Track {
			return x.Track < y.Track
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})

	if _, ro := g.(game.ReadOnly); ro {
		return // one save file for all setups: nothing to recognise from files; the user chooses (D-231)
	}

	i, how := -1, ""
	var short []int // equally likely setups, offered first in manual setup select
	// The file the game opened last decides first, except for games that keep their setups in
	// memory: ACC reads every setup when it lists them and none when one is loaded (D-149, D-153),
	// so for ACC the file times are not even looked at.
	byFile := true
	if c, ok := g.(game.SetupCacher); ok && c.CachesSetups() {
		byFile = false
	}
	// A game that names the setup file it loaded (iRacing's session text) decides before anything else (D-281).
	if k := byGameName(t.SetupName, rels); t.SetupName != "" && k >= 0 {
		i, how = k, "the setup the game says is loaded"
		if t.SetupChanged {
			how += " (changed in the garage after loading)"
		}
	}
	openedAny, filesKnown := false, false // the game opened a setup file since it started; SetupMan can tell
	if st := lastopened.Check(); i < 0 && byFile && st.Enabled {
		start := gameStart(g)
		opened := l.openedSince(start, paths)
		logOpened(g, start, names, opened)
		filesKnown = !start.IsZero()
		newest := newestOpened(opened)
		openedAny = len(newest) > 0
		switch {
		case len(newest) == 1:
			i, how = newest[0], "the file the game opened last"
		case len(newest) > 1:
			switch v := byValues(newest); {
			case len(v) == 1:
				i, how = v[0], fmt.Sprintf("the values, among %d files the game opened together", len(newest))
			case len(v) > 1:
				short = v
			}
		}
	} else if byFile {
		logOpened(g, time.Time{}, names, nil) // says the Windows setting is off
	}
	if i < 0 && short == nil {
		switch v := byValues(all); {
		case len(v) == 1:
			i, how = v[0], "the values"
		case len(v) > 1:
			short = v
		}
	}
	// Several fit equally well: the setup of the previous session on this car and track (in the last
	// few hours) wins when it is one of them (rig 2026-11-23: practice recognised 3040, qualifying
	// ten minutes later found 2635 and 3040 equally likely), D-180.
	curInShort := false
	for _, k := range short {
		curInShort = curInShort || ids[k] == r.setupID
	}
	if i < 0 && len(short) > 1 && !curInShort { // the setup being driven, when among them, stays
		if prev, err := l.db.PreviousSessionSetup(g.ID(), r.car, r.track, r.sessionID, time.Now().Add(-prevSessionWindow)); err == nil && prev != 0 {
			for _, k := range short {
				if ids[k] == prev {
					i, how = k, fmt.Sprintf("the setup of your previous session, among %s", shortText(names, short))
					short = nil
					break
				}
			}
		}
	}
	// A setup picked by hand stays while the car's setup values are the ones it had then; once
	// they change, another setup was loaded and SetupMan follows it again (D-177).
	now := setupKey(t)
	changed := now != "" && r.setKey != "" && now != r.setKey
	keepManual := r.manual && r.setupID != 0 && !changed
	r.shortlist = r.shortlist[:0]
	if i < 0 {
		for _, k := range short {
			r.shortlist = append(r.shortlist, Choice{ID: ids[k], Name: names[k], Track: trackOf[ids[k]]})
		}
		inShort := false
		for _, c := range r.shortlist {
			inShort = inShort || c.ID == r.setupID
		}
		if r.setupID != 0 && changed && !inShort && len(short) > 0 {
			// The values no longer fit the setup laps were going to: say "unknown" rather than
			// put the next laps under the wrong setup; manual setup select offers the likely ones.
			logMatch(g, t, len(ids), "", "", fmt.Sprintf("%q no longer fits the car's values; %s", r.setupName, shortText(names, short)))
			r.setupID, r.versionID, r.setupName, r.manual = 0, 0, "", false
			_ = l.db.SetSessionSetup(r.sessionID, 0, 0, "none", false)
			return
		}
		// None of the user's setups fits and the game opened none of their files: the game's own default setup
		// (issue #14, D-329). Only where SetupMan can tell: the car's setup values are known (real fuel, not the
		// placeholders of a loading session) and compared, and for games that open setup files, Windows records
		// when files are opened. A game that keeps its setups in memory (ACC) gives no such clue, and fuel or
		// electronics changed before leaving the pits make the user's own setup fit no more (code review
		// 2026-12-13): there only when the car has no setups for this track at all. Several that fit stay unknown.
		if len(short) == 0 && r.setupID == 0 && !r.noDefault && m != nil && t.Fuel > 0 && !openedAny &&
			((byFile && filesKnown) || (!byFile && len(all) == 0)) {
			if !r.isDefault {
				r.isDefault = true
				_ = l.db.SetSessionSetup(r.sessionID, 0, 0, "default", false)
				logMatch(g, t, len(ids), "", "", "none of your setups fits and the game opened none: the default setup")
			}
			return
		}
		if r.isDefault && len(short) > 0 { // some of the user's setups fit after all: unknown, they are offered
			r.isDefault = false
			_ = l.db.SetSessionSetup(r.sessionID, 0, 0, "none", false)
		}
		logMatch(g, t, len(ids), "", r.setupName, shortText(names, short))
		return // unsure: laps are recorded without a setup until the user picks one
	}
	if v := byValues(all); how == "the file the game opened last" && len(v) == 1 && v[0] != i {
		how += fmt.Sprintf(" (the values point to %q: changed in the game after loading?)", names[v[0]])
	}
	if keepManual && ids[i] != r.setupID {
		logMatch(g, t, len(ids), "", r.setupName, fmt.Sprintf("you chose it; the values point to %q but did not change since", names[i]))
		return
	}
	logMatch(g, t, len(ids), names[i], "", how)
	if ids[i] == r.setupID {
		r.setKey = now
		return
	}
	r.setupID, r.versionID, r.setupName, r.manual, r.setKey = ids[i], versions[i], names[i], false, now
	r.isDefault = false
	_ = l.db.SetSessionSetup(r.sessionID, ids[i], versions[i], "auto", false)
}

// byGameName finds the setup file the game says is loaded among the setups' paths: the same file name, and when
// several folders hold one of that name, the one whose folders match the end of the game's name (-1 = none or
// unsure).
func byGameName(name string, rels []string) int {
	name = strings.ToLower(strings.ReplaceAll(name, `\`, "/"))
	if name == "" {
		return -1
	}
	found, foundLen := -1, 0
	for k, rel := range rels {
		rel = strings.ToLower(rel)
		base := rel[strings.LastIndex(rel, "/")+1:]
		if base != name[strings.LastIndex(name, "/")+1:] {
			continue
		}
		n := 0 // how much of the game's path matches the end of this one
		for n < len(rel) && n < len(name) && rel[len(rel)-1-n] == name[len(name)-1-n] {
			n++
		}
		switch {
		case n > foundLen:
			found, foundLen = k, n
		case n == foundLen:
			found = -2 // as likely as another one
		}
	}
	if found < 0 {
		return -1
	}
	return found
}

func sameCar(g game.Game, a, b string) bool {
	if m, ok := g.(game.CarMatcher); ok {
		return m.SameCar(a, b)
	}
	return strings.EqualFold(a, b)
}

// unifyCars gives sessions and telemetry recorded before the car had a setup the name its setups use, so they
// are one car (D-231).
func (l *Library) unifyCars(g game.Game, scan *game.Scan) {
	m, ok := g.(game.CarMatcher)
	if !ok || l.db == nil {
		return
	}
	cars, err := l.db.RecordedCars(g.ID())
	if err != nil {
		return
	}
	for _, old := range cars {
		for _, c := range scan.Cars {
			if !strings.EqualFold(old, c.ID) && m.SameCar(old, c.ID) {
				if err := l.db.RenameRecordedCar(g.ID(), old, c.ID); err == nil {
					log.Printf("%s: sessions and telemetry of %q now under %q", g.ID(), old, c.ID)
				}
			}
		}
	}
}

// scannedCars are the ids of the cars that have setups.
func (l *Library) scannedCars(id string) []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []string
	if s := l.states[id]; s != nil && s.scan != nil {
		for _, c := range s.scan.Cars {
			out = append(out, c.ID)
		}
	}
	return out
}

// anyTrack: AC's "generic" folder holds setups for any track; iRacing setups whose folders and name name no
// track are for any track (D-281).
func anyTrack(gameID, track string) bool {
	return gameID == "ac" && strings.EqualFold(track, "generic") || gameID == "iracing" && track == "any"
}

// setupsAt returns a car's setups for the track a session is on: also those the game sorts under another name
// for that track (game.TrackMatcher).
func (l *Library) setupsAt(gameID, car, track string) ([]store.Setup, error) {
	setups, err := l.db.SetupsForTrack(gameID, car, track)
	if err != nil {
		return nil, err
	}
	if tm, ok := l.game(gameID).(game.TrackMatcher); ok {
		if st := tm.SetupTrack(track); st != "" && !strings.EqualFold(st, track) {
			more, err := l.db.SetupsForTrack(gameID, car, st)
			if err != nil {
				return nil, err
			}
			setups = append(setups, more...)
		}
	}
	return setups, nil
}

// otherTrackSetups returns the setups made for other tracks that may be driven here (Q-AC1), given
// this track's setups.
func (l *Library) otherTrackSetups(g game.Game, r *recorder, home []store.Setup) []store.Setup {
	_, readOnly := g.(game.ReadOnly) // AC Rally: a setup is saved for one stage but used on every stage (D-231)
	inFolder := false
	isHome := map[int64]bool{}
	for _, s := range home {
		inFolder = inFolder || s.RelPath != ""
		isHome[s.ID] = true
	}
	all, err := l.db.SetupsForGame(g.ID())
	if err != nil {
		return nil
	}
	var out []store.Setup
	for _, s := range all {
		if s.RelPath == "" || !sameCar(g, s.Car, r.car) || strings.EqualFold(s.Track, r.track) || isHome[s.ID] {
			continue
		}
		if !inFolder || readOnly || anyTrack(g.ID(), s.Track) {
			out = append(out, s)
		}
	}
	return out
}

// noteTelemetryLaps notes whether the setup being driven has telemetry laps 0 in its file, so the
// game saves no telemetry of these laps (D-206; the owner drove 70 minutes without telemetry). When
// SetupMan isn't sure which setup it is: only when every likely one has 0. Reads only; one or a few
// small files, when the setup is looked up.
func (l *Library) noteTelemetryLaps(gameID string, r *recorder) {
	field := telemetryLapsField[gameID]
	if field == "" {
		return
	}
	ids := []int64{r.setupID}
	if r.setupID == 0 {
		ids = ids[:0]
		for _, c := range r.shortlist {
			ids = append(ids, c.ID)
		}
	}
	was := r.noTele
	r.noTele = len(ids) > 0
	for _, id := range ids {
		r.noTele = r.noTele && l.telemetryLapsZero(gameID, field, id)
	}
	if r.noTele && !was {
		log.Printf("rec %s: telemetry laps is 0 in the setup driven: the game saves no telemetry", gameID)
	}
}

// telemetryLapsZero: the setup's file in the game folder has telemetry laps 0 (false when unknown).
func (l *Library) telemetryLapsZero(gameID, field string, setupID int64) bool {
	s, err := l.db.Setup(setupID)
	root := l.folderOf(gameID)
	if err != nil || s == nil || s.RelPath == "" || root == "" {
		return false
	}
	raw, err := lastopened.ReadFile(filepath.Join(root, filepath.FromSlash(s.RelPath)))
	if err != nil {
		return false
	}
	fields, err := l.game(gameID).ParseSetup(raw)
	if err != nil {
		return false
	}
	for _, f := range fields {
		if f.Path == field {
			return f.IsNumber() && f.Num == 0
		}
	}
	return false
}

// shortText names the equally likely setups for the log.
func shortText(names []string, short []int) string {
	if len(short) == 0 {
		return ""
	}
	q := make([]string, len(short))
	for k, i := range short {
		q[k] = fmt.Sprintf("%q", names[i])
	}
	return "equally likely: " + strings.Join(q, ", ")
}

// SetSessionSetup lets the user say which setup was driven in a session; its laps move along.
func (l *Library) SetSessionSetup(sessionID, setupID int64) error {
	if l.db == nil {
		return ErrNoHistory
	}
	var versionID int64
	if setupID != 0 {
		s, err := l.db.Setup(setupID)
		if err != nil || s == nil {
			return history.ErrNotFound
		}
		versionID = s.DiskVersionID
		if versionID == 0 {
			if v, _ := l.db.LatestVersion(setupID); v != nil {
				versionID = v.ID
			}
		}
	}
	if err := l.db.SetSessionSetup(sessionID, setupID, versionID, "manual", true); err != nil {
		return err
	}
	l.recMu.Lock()
	for id, r := range l.recs {
		if r != nil && r.sessionID == sessionID {
			r.setupID, r.versionID, r.setupName = setupID, versionID, ""
			r.manual, r.setKey = setupID != 0, r.lastKey
			r.shortlist = nil
			r.isDefault, r.noDefault = false, true
			if s, _ := l.db.Setup(setupID); s != nil {
				r.setupName = s.Name
			}
			l.noteTelemetryLaps(id, r)
		}
	}
	l.recMu.Unlock()
	l.publish(Event{Type: "history-changed"})
	l.publish(Event{Type: "recording"})
	return nil
}

// setupVersion is the version of a setup that is in the game folder (else its newest).
func (l *Library) setupVersion(setupID int64) (int64, error) {
	s, err := l.db.Setup(setupID)
	if err != nil || s == nil {
		return 0, history.ErrNotFound
	}
	if s.DiskVersionID != 0 {
		return s.DiskVersionID, nil
	}
	if v, _ := l.db.LatestVersion(setupID); v != nil {
		return v.ID, nil
	}
	return 0, nil
}

// SetRecordingSetup says which setup is driven now, from the top bar (D-177). On track it applies
// to the current stint (since the car left the pits) and the laps after it; in the pits, to the
// laps from now on (the laps before were driven with what was loaded then). It stays until the
// car's setup values change. Earlier stints are changed on the session page.
func (l *Library) SetRecordingSetup(setupID int64) error {
	if l.db == nil {
		return ErrNoHistory
	}
	versionID, err := l.setupVersion(setupID)
	if err != nil {
		return err
	}
	l.recMu.Lock()
	var r *recorder
	gameID := ""
	for id, x := range l.recs {
		if x != nil && x.sessionID != 0 {
			r, gameID = x, id
		}
	}
	if r == nil {
		l.recMu.Unlock()
		return errors.New("no session is being recorded")
	}
	from := "now on"
	if !r.wasInPits && !r.stintStart.IsZero() {
		from = "the start of this stint"
		if err := l.db.SetLapsSetupSince(r.sessionID, r.stintStart, setupID, versionID); err != nil {
			l.recMu.Unlock()
			return err
		}
	}
	_ = l.db.SetSessionSetup(r.sessionID, setupID, versionID, "manual", false)
	r.setupID, r.versionID, r.setupName = setupID, versionID, ""
	if s, _ := l.db.Setup(setupID); s != nil {
		r.setupName = s.Name
	}
	r.manual, r.setKey, r.shortlist = true, r.lastKey, nil
	r.isDefault, r.noDefault = false, true
	l.noteTelemetryLaps(gameID, r)
	log.Printf("rec: setup set by hand to %q (from %s)", r.setupName, from)
	l.recMu.Unlock()
	l.publish(Event{Type: "history-changed"})
	l.publish(Event{Type: "recording"})
	return nil
}

// SetStintSetup gives the laps of one stint of a session another setup (session page, D-177).
func (l *Library) SetStintSetup(sessionID int64, stint int, setupID int64) error {
	if l.db == nil {
		return ErrNoHistory
	}
	var versionID int64
	if setupID != 0 {
		v, err := l.setupVersion(setupID)
		if err != nil {
			return err
		}
		versionID = v
	}
	rep, err := l.SessionReport(sessionID)
	if err != nil {
		return err
	}
	if stint < 1 || stint > len(rep.Stints) {
		return history.ErrNotFound
	}
	st := rep.Stints[stint-1]
	var ids []int64
	for _, lr := range rep.Laps {
		if lr.N >= st.FromLap && lr.N <= st.ToLap {
			ids = append(ids, lr.ID)
		}
	}
	if err := l.db.SetLapsSetup(sessionID, ids, setupID, versionID); err != nil {
		return err
	}
	last := stint == len(rep.Stints)
	if last { // the session's own setup follows its last stint (shown in lists)
		_ = l.db.SetSessionSetup(sessionID, setupID, versionID, "manual", false)
	}
	l.recMu.Lock()
	for id, r := range l.recs {
		if r != nil && r.sessionID == sessionID && last {
			r.setupID, r.versionID, r.setupName = setupID, versionID, ""
			if s, _ := l.db.Setup(setupID); s != nil {
				r.setupName = s.Name
			}
			r.manual, r.setKey, r.shortlist = setupID != 0, r.lastKey, nil
			l.noteTelemetryLaps(id, r)
		}
	}
	l.recMu.Unlock()
	l.publish(Event{Type: "history-changed"})
	l.publish(Event{Type: "recording"})
	return nil
}
