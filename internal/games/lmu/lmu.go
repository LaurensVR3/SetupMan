// Package lmu supports Le Mans Ultimate (D-263): setups are .svm text files in
// <install>\UserData\player\Settings\<track>\<name>.svm, with the car named inside the file.
package lmu

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
	"setupman/internal/setup"
)

// SteamAppID is Le Mans Ultimate's Steam application id.
const SteamAppID = "2399420"

// Game is the LMU implementation of game.Game.
type Game struct {
	cars  sync.Map  // car id → game.Car, learned from the setups (for telemetry of the same cars)
	vehs  sync.Map  // .veh file name (lower case) → car id, from the setups' //VEH lines (live data names the .veh)
	texts stepTexts // the game's texts of each setting's steps, learned from the setups (D-271)

	live     *acc.Live
	liveMu   sync.Mutex
	clock    liveClock
	lastRead time.Time // the last look for the shared memory (only while LMU's program runs)
	noBlock  time.Time // since when LMU runs without its shared memory (plugins off, D-272); zero = it has one
	blockET  float64   // the block's session clock at the last read (a clock that moves = a live block)
	stale    bool      // the last block found was left over from an earlier LMU (logged once)
	readErr  string    // the last error reading the block, other than none being there (logged once)
	version  int       // the game version the block gives
	badReads int       // reads in a row whose parts don't agree (check.go)
	// badLayout: why the block doesn't fit SetupMan's layout (a game update, D-279); "" = it fits
	badLayout string
	// The LMU run whose block was found live: a block stays live while that run lasts, even when LMU
	// replaces its window (code review 2026-12-06).
	liveHwnd   uint64
	liveStart  time.Time
	startAt    time.Time // LMU's start time as last looked up (cached: a process list costs a few ms)
	startCheck time.Time

	namesMu sync.Mutex
	namesAt time.Time
	tracks  []string
}

// exe is LMU's game program (found on the rig 2026-12-02, R-14). Its shared memory alone is not proof that
// LMU runs: SimHub keeps the block open after the game has closed (R-82, D-266).
const exe = "Le Mans Ultimate.exe"

// New creates the LMU game: live data is read from the game's own shared memory (live.go) while its
// program runs.
func New() *Game {
	g := &Game{}
	g.live = acc.NewLive(g.read, exe)
	return g
}

// WarmTyres: LMU's tyres leave the garage warm (24.9 psi in the garage, 24–25 psi on track, with the
// setup at 136 kPa cold), and no hot target for LMU is known (D-269).
func (g *Game) WarmTyres() bool { return true }

// StartedAt returns when LMU's program started (D-147): only setups opened since then can be the one
// being driven.
func (g *Game) StartedAt() (time.Time, bool) { return gamekit.StartedAt(exe) }

func (g *Game) ID() string       { return "lmu" }
func (g *Game) Name() string     { return "Le Mans Ultimate" }
func (g *Game) Short() string    { return "LMU" }
func (g *Game) SetupExt() string { return ".svm" }

// TrackFoldersOnly: LMU keeps setups in <track>/<file>; the car is named inside the file.
func (g *Game) TrackFoldersOnly() bool { return true }

// SteamApp: the game's id on Steam (logo).
func (g *Game) SteamApp() string { return SteamAppID }

// Detect looks for LMU via Steam; its setups are in the game's own folder.
func (g *Game) Detect() game.Detection {
	var d game.Detection
	installed, dir := gamekit.SteamGame(SteamAppID)
	d.Installed = installed
	if dir != "" {
		if f := filepath.Join(dir, "UserData", "player", "Settings"); gamekit.IsDir(f) {
			d.Folder, d.Installed = f, true
		}
	}
	return d
}

// ParseSetup turns stored file content back into comparable fields.
// It also learns the car's readable name, so a setup that isn't in the game's folder (a data pack from
// someone else) names its car too (D-270), and the texts of its steps; each setting it can change gets the
// texts known for its other steps (D-271).
func (g *Game) ParseSetup(content []byte) ([]setup.Field, error) {
	fields, err := Parse(content)
	if err != nil {
		return fields, err
	}
	car := g.carOf(fields).ID
	for i, f := range fields {
		if changeable(f) {
			fields[i].StepTexts = g.texts.all(car, f)
		}
	}
	return fields, nil
}

// Scan reads an LMU Settings folder (read-only).
func (g *Game) Scan(folder string) (*game.Scan, error) {
	lay := gamekit.TrackLayout{
		Layout: gamekit.Layout{
			Ext:   ".svm",
			Parse: Parse,
			Track: trackName,
			Hint:  `No setups found. Choose the folder that contains the track folders (normally <Steam library>\steamapps\common\Le Mans Ultimate\UserData\player\Settings).`,
		},
		CarOf: g.carOf,
	}
	return lay.Scan(folder)
}

// carOf reads the car from a setup's header: the id from the //VEH line, the name and class from
// VehicleClassSetting ("ELMS2026 GT3 Porsche_911_GT3_R_LMGT3" → "Porsche 911 GT3 R", GT3).
func (g *Game) carOf(fields []setup.Field) game.Car {
	c := game.Car{ID: carID(fields)}
	if c.ID == "" {
		return c
	}
	class, car := classes(headerValue(fields, "VehicleClassSetting"))
	if car == "" {
		car = c.ID
	}
	if i := strings.LastIndex(car, "_"); i > 0 { // "…_LMGT3": the class again
		if _, ok := knownClasses[strings.ToLower(car[i+1:])]; ok {
			car = car[:i]
		}
	}
	// only the underscores are spaces: splitting at capitals made "Mc Laren 720 S" (rig 2026-12-02)
	c.Name, c.Class = strings.Join(strings.Fields(strings.ReplaceAll(car, "_", " ")), " "), class
	if c.Class == "" {
		c.Class = "Cars"
	}
	c.Brand = strings.Fields(c.Name + " ?")[0]
	g.cars.Store(c.ID, c)
	g.texts.learn(c.ID, fields)
	if veh := strings.ReplaceAll(headerValue(fields, "VEH"), `\`, "/"); veh != "" {
		g.vehs.Store(strings.ToLower(veh[strings.LastIndex(veh, "/")+1:]), c.ID)
	}
	return c
}

// SetupCar is the car a setup file is for (importing refuses a setup of another car).
func (g *Game) SetupCar(fields []setup.Field) string { return carID(fields) }

// IsWet: rain tyres on all four wheels, from the compound's text. The text is in the language of whoever
// saved the setup, so the word for rain or wet is looked for in the languages LMU offers.
func (g *Game) IsWet(fields []setup.Field) bool {
	n := 0
	for _, f := range fields {
		if strings.HasSuffix(f.Path, ".CompoundSetting") {
			if !wetText(f.Shown) {
				return false
			}
			n++
		}
	}
	return n > 0
}

var wetWords = []string{"wet", "rain", "bagnat", "pioggia", "regen", "nass", "pluie", "mouill", "lluvia", "mojad", "chuva", "molhad"}

func wetText(s string) bool {
	s = strings.ToLower(s)
	for _, w := range wetWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// CarInfo and TrackName give readable names for telemetry of cars and tracks without setups.
func (g *Game) CarInfo(id string) (name, brand, class string) {
	if v, ok := g.cars.Load(id); ok {
		c := v.(game.Car)
		return c.Name, c.Brand, c.Class
	}
	n := gamekit.Words(id)
	return n, strings.Fields(n + " ?")[0], "Cars"
}

// TrackName returns the track's readable name.
func (g *Game) TrackName(id string) string { return trackName(id) }

// Readable names of LMU's circuits, by their folder name in letters only ("Lemans" is a folder LMU makes,
// seen in other drivers' setups), and by words of their full names (the live data may give "Circuit de la
// Sarthe"); any other folder gets a name made from the folder name.
var trackNames = map[string]string{
	"lemans": "Le Mans", "sarthe": "Le Mans", "qatar": "Losail (Qatar)", "losail": "Losail (Qatar)", "lusail": "Losail (Qatar)",
	"spa": "Spa-Francorchamps", "francorchamps": "Spa-Francorchamps", "portimao": "Portimão", "algarve": "Portimão",
	"cota": "Circuit of the Americas", "circuitoftheamericas": "Circuit of the Americas", "paulricard": "Paul Ricard",
	"interlagos": "Interlagos", "josecarlospace": "Interlagos", "bahrain": "Bahrain", "fuji": "Fuji", "monza": "Monza",
	"imola": "Imola", "enzoedinoferrari": "Imola", "sebring": "Sebring", "barcelona": "Barcelona", "catalunya": "Barcelona",
	"silverstone": "Silverstone",
}

func trackName(folder string) string {
	key := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, strings.ToLower(folder))
	if n, ok := trackNames[key]; ok {
		return n
	}
	best := "" // the longest known word in the name, at least 4 letters
	for k := range trackNames {
		if len(k) >= 4 && len(k) > len(best) && strings.Contains(key, k) {
			best = k
		}
	}
	if best != "" {
		return trackNames[best]
	}
	return gamekit.Words(folder)
}

// Programs are the game's program file names (lap video's game capture, D-301).
func (g *Game) Programs() []string { return []string{exe} }
