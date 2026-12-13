package ace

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

// AC EVO's live data (D-215), from Kunos' "SharedFileOut.h" document (version 2026-04-28). The
// offsets were computed from it with C's own alignment (nothing is packed; the sub-structures have
// fixed sizes); the physics page is ACC's. Every value is checked for plausibility. Still to be
// checked on the rig (R-43).
const (
	evoPhysics  = `Local\acevo_pmf_physics`
	evoGraphics = `Local\acevo_pmf_graphics`
	evoStatic   = `Local\acevo_pmf_static`

	physicsSize  = 568
	graphicsSize = 3932
	staticSize   = 208

	// physics
	pFuel, pSpeed, pPress, pCore, pAir, pRoad, pBias = 12, 28, 88, 152, 288, 292, 564
	// graphics
	gStatus, gCurrentMs, gFuel, gNpos, gLocation = 4, 188, 196, 1244, 1388
	gElectronics, gLaps, gLastMs                 = 1872, 2384, 2396
	gPhase, gTimeLeft, gTotalLap                 = 2476, 2476 + 48, 2476 + 68
	gCarModel, gPitBox, gPitLane, gValid         = 3086, 3119, 3120, 3121
	gMaxFuel                                     = 3928
	eTC, eABS, eMap                              = 0, 2, 12
	// static
	sSession, sName, sTrack, sConfig = 32, 36, 136, 169
)

func u8(b []byte, o int) int  { return int(b[o]) }
func i32(b []byte, o int) int { return int(int32(binary.LittleEndian.Uint32(b[o:]))) }
func f32(b []byte, o int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[o:])))
}

// cstr reads a zero-terminated text of at most n bytes.
func cstr(b []byte, o, n int) string {
	s := b[o : o+n]
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	return strings.TrimSpace(string(s))
}

// read takes one sample of the live data.
func (g *Game) read() acc.Sample {
	var pages [3][]byte
	for i, p := range []struct {
		name string
		size int
	}{{evoGraphics, graphicsSize}, {evoPhysics, physicsSize}, {evoStatic, staticSize}} {
		b, err := acc.ReadShared(p.name, p.size)
		if err != nil {
			return g.readFailed(err)
		}
		pages[i] = b
	}
	gr, ph, st := pages[0], pages[1], pages[2]
	g.liveMu.Lock()
	g.readErr = ""
	if err := pagesFit(gr, st); err != nil {
		// A mismatch can last a moment while a session loads; five reads in a row (about 10 s) mean the layout changed.
		g.badReads++
		if g.badReads >= 5 {
			g.layoutBroken(err.Error())
		}
		g.liveMu.Unlock()
		if g.badReads >= 5 {
			return acc.Sample{Absent: true}
		}
		return acc.Sample{}
	}
	if g.badReads >= 5 {
		log.Printf("game AC EVO: live data matches SetupMan's layout again")
	}
	g.badReads, g.badLayout = 0, ""
	g.liveMu.Unlock()
	return parseLive(ph, gr, st, g.carFolder, g.trackFolder)
}

// readFailed: a page could not be read. A page smaller than SetupMan's layout means a game update changed it
// (D-279); other errors are logged once (none at all is normal: AC EVO makes its pages only when a session starts).
func (g *Game) readFailed(err error) acc.Sample {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	var small *acc.TooSmallError
	if errors.As(err, &small) {
		g.layoutBroken(small.Error())
		return acc.Sample{Absent: true}
	}
	if msg := err.Error(); !errors.Is(err, syscall.Errno(2)) && msg != g.readErr {
		log.Printf("game AC EVO: live data can't be read: %v", err)
		g.readErr = msg
	}
	return acc.Sample{}
}

// layoutBroken: the pages don't fit SetupMan's layout any more (a game update); logged once, shown as a notice.
func (g *Game) layoutBroken(why string) {
	if g.badLayout == "" {
		log.Printf("game AC EVO: live data does not match SetupMan's layout: %s. Not used until SetupMan is updated", why)
	}
	g.badLayout = why
}

// LiveHint: AC EVO runs but its live data doesn't fit SetupMan's layout (a game update, D-279).
func (g *Game) LiveHint() string {
	g.liveMu.Lock()
	defer g.liveMu.Unlock()
	if g.badLayout == "" {
		return ""
	}
	return "AC EVO's live data has changed (probably a game update), so SetupMan records no laps or telemetry " +
		"until it is updated. Setups can still be viewed and changed."
}

// parseLive turns the three pages into a sample; car and track turn the game's names into the names of
// its setup folders.
func parseLive(ph, gr, st []byte, car, track func(string) string) acc.Sample {
	if len(ph) < physicsSize || len(gr) < graphicsSize || len(st) < staticSize {
		return acc.Sample{}
	}
	status := i32(gr, gStatus)
	if status < 0 || status > 3 {
		return acc.Sample{} // not the layout SetupMan knows
	}
	s := acc.Sample{OK: true, Status: int32(status), InPit: u8(gr, gPitBox) == 1, Speed: float32(f32(ph, pSpeed))}
	t := game.Telemetry{Live: status == 2, Off: status == 0, Session: session(i32(st, sSession), cstr(st, sName, 33), cstr(gr, gPhase, 33)),
		CompletedLaps: i32(gr, gLaps), LastLapMs: i32(gr, gLastMs), InPit: s.InPit, TC: -1, ABS: -1, Map: -1}
	if t.CompletedLaps < 0 || t.CompletedLaps > 5000 {
		t.CompletedLaps = 0
	}
	if t.LastLapMs < 0 || t.LastLapMs > 3_600_000 {
		t.LastLapMs = 0
	}
	if v := i32(gr, gCurrentMs); v >= 0 && v <= 3_600_000 {
		t.CurrentLapMs, t.CurrentKnown = v, true
	}
	// The pit lane: the flag, or the car's place on the track when the game gives it.
	if v := u8(gr, gPitLane); v <= 1 {
		t.InPitLane, t.PitLaneKnown = v == 1, true
	}
	if v := i32(gr, gLocation); v >= 1 && v <= 3 {
		t.InPitLane, t.PitLaneKnown = true, true
	}
	if v := u8(gr, gValid); v <= 1 {
		t.ValidLap, t.ValidKnown = v == 1, true
	}
	for _, v := range []float64{f32(gr, gFuel), f32(ph, pFuel)} {
		if v > 0 && v < 500 && !math.IsNaN(v) {
			t.Fuel = v
			break
		}
	}
	if air, road := f32(ph, pAir), f32(ph, pRoad); air > -30 && air < 60 && road > -30 && road < 80 && (air != 0 || road != 0) {
		t.AirTemp, t.RoadTemp, t.TempsKnown = air, road, true
	}
	if b := f32(ph, pBias); b > 0 && b < 100 {
		t.BrakeBias, t.BiasKnown = b, true
	}
	for _, e := range []struct {
		dst *int
		off int
	}{{&t.TC, eTC}, {&t.ABS, eABS}, {&t.Map, eMap}} {
		if v := int(int8(gr[gElectronics+e.off])); v >= 0 && v <= 20 {
			*e.dst = v
		}
	}
	t.Pressures, t.PressuresKnown = four(ph, pPress, 10, 50)
	t.TyreTemps, t.TyreTempsKnown = four(ph, pCore, 1, 200)
	// Free roam (0.10) has no session length: its clock counts on below zero (seen on the rig, D-319).
	freeRoam := strings.EqualFold(cstr(st, sName, 33), "Free Roam") || strings.EqualFold(cstr(st, sConfig, 33), "Freeroam")
	if v := i32(gr, gTimeLeft); v > -86_400_000 && v < 86_400_000 && v != 0 && !freeRoam {
		t.TimeLeftMs, t.TimeLeftKnown = float64(v), true
	}
	if v := i32(gr, gTotalLap); v > 0 && v < 1000 {
		t.SessionLaps = v
	}
	if v := f32(gr, gNpos); v >= 0 && v <= 1 {
		t.LapProgress, t.ProgressKnown = v, true
	}
	if v := f32(gr, gMaxFuel); v > 10 && v < 500 {
		t.TankSize, t.TankKnown = v, true
	}
	t.Car, t.Track = car(cstr(gr, gCarModel, 33)), track(cstr(st, sTrack, 33))
	t.TeleTrack = cstr(st, sTrack, 33) // as AC EVO names its MoTeC folders ("Brands HatchIndy"); free roam has no layout
	if !freeRoam {
		t.TeleTrack += cstr(st, sConfig, 33)
	}
	s.T = t
	return s
}

func four(b []byte, off int, lo, hi float64) (v [4]float64, ok bool) {
	for i := range v {
		if v[i] = f32(b, off+4*i); !(v[i] >= lo && v[i] <= hi) {
			return [4]float64{}, false
		}
	}
	return v, true
}

// session names the session as SetupMan does, from the game's own name for it, else its type.
func session(kind int, name, phase string) string {
	for _, s := range []string{strings.ToLower(name), strings.ToLower(phase)} {
		switch {
		case strings.Contains(s, "qual"):
			return "qualifying"
		case strings.Contains(s, "practice"):
			return "practice"
		case strings.Contains(s, "race"):
			return "race"
		}
	}
	return map[int]string{0: "time attack", 1: "race", 2: "hotstint", 3: "practice"}[kind]
}

// plain reduces a name to its letters and digits, without AC's "ks_": the live data may give an id
// ("ks_ferrari_296_gt3") where the setups folder has the readable name ("Ferrari 296 GT3").
func plain(s string) string {
	s = strings.TrimPrefix(strings.ToLower(s), "ks_")
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// pick returns the name among names that means the same as s, else s itself.
func pick(s string, names []string) string {
	for _, n := range names {
		if plain(n) == plain(s) {
			return n
		}
	}
	return s
}

func subfolders(dir string) []string {
	var out []string
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// folderNames are the car folders and, under them, the track folders AC EVO has made; looked up again
// at most every 30 s (they only change when a setup for a new car or track is saved).
func (g *Game) folderNames() (cars, tracks []string) {
	g.namesMu.Lock()
	defer g.namesMu.Unlock()
	if time.Since(g.namesAt) < 30*time.Second {
		return g.cars, g.tracks
	}
	g.namesAt, g.cars, g.tracks = time.Now(), nil, nil
	sg := gamekit.SavedGames()
	if sg == "" {
		return
	}
	root := filepath.Join(sg, "ACE", "Car Setups")
	g.cars = subfolders(root)
	for _, c := range g.cars {
		g.tracks = append(g.tracks, subfolders(filepath.Join(root, c))...)
	}
	g.cars = append(g.cars, subfolders(filepath.Join(sg, "ACE", "MoTec"))...)
	return g.cars, g.tracks
}

func (g *Game) carFolder(model string) string {
	cars, _ := g.folderNames()
	return pick(model, cars)
}

func (g *Game) trackFolder(track string) string {
	_, tracks := g.folderNames()
	return pick(track, tracks)
}

// SessionTrack gives the track of the recorded sessions a telemetry track belongs to: the same without
// the layout ("road atlantagp" is driven in sessions at "road atlanta").
func (g *Game) SessionTrack(id string) string {
	for _, l := range layouts {
		if s := strings.TrimSuffix(id, l); s != id && s != "" && !strings.HasSuffix(s, " ") {
			return s
		}
	}
	return id
}

// Telemetry returns the latest live data snapshot, for recording laps (false when AC EVO isn't running).
func (g *Game) Telemetry() (game.Telemetry, bool) { return g.live.Telemetry() }

// StartedAt returns when AC EVO's program started (D-147).
func (g *Game) StartedAt() (time.Time, bool) { return gamekit.StartedAt(exe) }
