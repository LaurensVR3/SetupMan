// Package r3e supports RaceRoom Racing Experience (D-282). RaceRoom saves setups as
// Documents\My Games\SimBin\RaceRoom Racing Experience\UserData\CarSetups\<track>\<layout>\<car>_<name>.svm:
// the folders use the game's names for the track and layout, the file name starts with the car (both written
// as "slugs": lower case, other characters as underscores). The files are encrypted by RaceRoom, so SetupMan
// keeps, versions and manages them but can't show their values. Live data comes from RaceRoom's shared memory
// ($R3E, layout.go); SetupMan records laps and telemetry from it.
package r3e

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
	"setupman/internal/setup"
)

// SteamAppID is RaceRoom's id on Steam.
const SteamAppID = "211500"

// exes: RaceRoom's program as CrewChief and Sim Racing SDK (open source) know it; not yet read on the rig
// (R-14, Q-NG4).
var exes = []string{"RRRE64.exe", "RRRE.exe"}

// unknownCar: setups whose file name starts with no car SetupMan knows (RaceRoom's car list not found).
const unknownCar = "unknown"

// Game is the RaceRoom implementation of game.Game.
type Game struct {
	cat    catalogCache
	live   *acc.Live
	liveMu sync.Mutex
	lv     liveState
}

// New creates the RaceRoom game.
func New() *Game {
	g := &Game{}
	g.live = acc.NewLive(g.read, exes...)
	return g
}

func (g *Game) ID() string       { return "r3e" }
func (g *Game) Name() string     { return "RaceRoom Racing Experience" }
func (g *Game) Short() string    { return "RaceRoom" }
func (g *Game) SetupExt() string { return ".svm" }
func (g *Game) SteamApp() string { return SteamAppID }

// TrackFoldersOnly: setups lie in <track>/<layout>/, the car is in the file name.
func (g *Game) TrackFoldersOnly() bool { return true }

// StartedAt returns when RaceRoom's program started (D-147).
func (g *Game) StartedAt() (time.Time, bool) { return gamekit.StartedAt(exes...) }

// userFolder is one "RaceRoom Racing Experience*" folder in Documents\My Games\SimBin; the game writes the
// folder of its program into GameInstallDir.ini there each time it starts.
type userFolder struct {
	root, exeDir string
	launched     time.Time
}

func userFolders() []userFolder {
	d := gamekit.Documents()
	if d == "" {
		return nil
	}
	simbin := filepath.Join(d, "My Games", "SimBin")
	es, err := os.ReadDir(simbin)
	if err != nil {
		return nil
	}
	var out []userFolder
	for _, e := range es {
		if !e.IsDir() || !strings.HasPrefix(strings.ToLower(e.Name()), "raceroom racing experience") {
			continue
		}
		u := userFolder{root: filepath.Join(simbin, e.Name())}
		ini := filepath.Join(u.root, "GameInstallDir.ini")
		if st, err := os.Stat(ini); err == nil {
			u.launched = st.ModTime()
			if b, err := os.ReadFile(ini); err == nil {
				sc := bufio.NewScanner(bytes.NewReader(b))
				for sc.Scan() {
					line := strings.TrimSpace(sc.Text())
					if len(line) > 15 && strings.EqualFold(line[:15], "GameInstallDir=") {
						u.exeDir = strings.TrimRight(strings.TrimSpace(line[15:]), `\/`)
					}
				}
			}
		}
		out = append(out, u)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].launched.After(out[j].launched) })
	return out
}

// Detect: the newest user folder's UserData\CarSetups (the game makes it with the first saved setup).
func (g *Game) Detect() game.Detection {
	var d game.Detection
	for _, u := range userFolders() {
		d.Installed = true
		if f := filepath.Join(u.root, "UserData", "CarSetups"); gamekit.IsDir(f) {
			d.Folder = f
			break
		}
	}
	if !d.Installed {
		d.Installed, _ = gamekit.SteamGame(SteamAppID)
	}
	return d
}

// catalogPath finds r3e-data.json: in the Steam install, else in the folder the game wrote into its
// GameInstallDir.ini.
func catalogPath() string {
	if ok, dir := gamekit.SteamGame(SteamAppID); ok && dir != "" {
		if p := catalogIn(dir); fileExists(p) {
			return p
		}
	}
	for _, u := range userFolders() {
		if u.exeDir == "" {
			continue
		}
		for _, p := range []string{filepath.Join(u.exeDir, "GameData", "General", "r3e-data.json"), catalogIn(filepath.Dir(u.exeDir))} {
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func (g *Game) catalog() *catalog { return g.cat.get(catalogPath) }

// ParseSetup: RaceRoom's setup files are encrypted; a setup is known by its content (setup.ContentPath). Files
// of old game versions written as text ("Key=Value" lines) are shown with their values.
func (g *Game) ParseSetup(content []byte) ([]setup.Field, error) {
	if len(content) < 16 {
		return nil, errors.New("not a RaceRoom setup file (too short)")
	}
	if fs := textFields(content); len(fs) > 0 {
		return fs, nil
	}
	sum := sha256.Sum256(content)
	return []setup.Field{setup.ContentField(hex.EncodeToString(sum[:]))}, nil
}

// textFields reads a setup written as text: "[Section]" lines and "Key=Value" lines. nil = not text.
func textFields(b []byte) []setup.Field {
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil
	}
	var out []setup.Field
	section := "Setup"
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "//", 2)[0])
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" {
			continue
		}
		p := section + "." + k
		if seen[p] {
			continue
		}
		seen[p] = true
		f := setup.Field{Path: p, Label: k, Section: section, Value: v, Kind: "string", NoEdit: true}
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			f.Num, f.Kind = n, "float"
			if !strings.Contains(v, ".") {
				f.Kind = "int"
			}
		}
		out = append(out, f)
	}
	if len(out) < 3 {
		return nil
	}
	return out
}

// Scan reads the setups folder (read-only, D-07): <track>/<layout>/<car>_<name>.svm.
func (g *Game) Scan(folder string) (*game.Scan, error) {
	cat := g.catalog()
	lay := gamekit.FileLayout{
		Layout: gamekit.Layout{
			Ext:   ".svm",
			Parse: g.ParseSetup,
			Hint:  `No setups found. Choose RaceRoom's CarSetups folder, which holds one folder per track (normally Documents\My Games\SimBin\RaceRoom Racing Experience\UserData\CarSetups).`,
		},
		Depth: 2,
		Place: func(dirs []string, file string, s *setup.Setup) (game.Car, game.Track, string) {
			carSlug, _ := cat.carOfFile(file)
			if carSlug == "" {
				carSlug = unknownCar
			}
			name, brand, class := g.carInfo(cat, carSlug)
			t := game.Track{ID: trackID(dirs[0], dirs[1]), Name: dirs[0] + " – " + dirs[1], Folder: dirs[0] + "/" + dirs[1]}
			return game.Car{ID: carSlug, Name: name, Brand: brand, Class: class}, t, ""
		},
	}
	return lay.Scan(folder)
}

// CarInfo names a car (its slug).
func (g *Game) CarInfo(id string) (name, brand, class string) { return g.carInfo(g.catalog(), id) }

func (g *Game) carInfo(cat *catalog, id string) (name, brand, class string) {
	if id == unknownCar {
		return "Car not known yet", "?", "Cars"
	}
	if cat != nil {
		if c, ok := cat.bySlug[id]; ok {
			class = cat.className(c.Class)
			if class == "" {
				class = "Cars"
			}
			brand = c.BrandName
			if brand == "" {
				brand = strings.Fields(c.Name + " ?")[0]
			}
			return c.Name, brand, class
		}
	}
	name = gamekit.Words(id)
	return name, strings.Fields(name + " ?")[0], "Cars"
}

// TrackName names a track layout.
func (g *Game) TrackName(id string) string {
	if cat := g.catalog(); cat != nil {
		if l, ok := cat.layouts[id]; ok {
			return l.track + " – " + l.layout
		}
	}
	t, l, _ := strings.Cut(id, ".")
	if l == "" {
		return gamekit.Words(t)
	}
	return gamekit.Words(t) + " – " + gamekit.Words(l)
}

// TrackFolder names the folders RaceRoom keeps a track layout's setups in ("Spa-Francorchamps/Grand Prix").
func (g *Game) TrackFolder(id string) string {
	if cat := g.catalog(); cat != nil {
		if l, ok := cat.layouts[id]; ok {
			return safeFolder(l.track) + "/" + safeFolder(l.layout)
		}
	}
	return "" // not known: SetupMan makes no folder RaceRoom would not read
}

func safeFolder(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '_'
		}
		return r
	}, s)
}

// GameNameFor: RaceRoom lists a car's setups by the start of their file names, so a setup's name begins with
// the car and is written as RaceRoom writes names ("audi_r8_lms_race_26c").
func (g *Game) GameNameFor(car, name string) string {
	s := slug(name)
	if s == "" {
		return name
	}
	if car != "" && car != unknownCar && !strings.HasPrefix(s, car+"_") && s != car {
		s = car + "_" + s
	}
	return s
}

// SplitName separates the car from the rest of a setup's name ("audi_r8_lms_race" → "audi_r8_lms", "race").
func (g *Game) SplitName(car, name string) (prefix, rest string) {
	if car != "" && car != unknownCar && strings.HasPrefix(strings.ToLower(name), car+"_") {
		return name[:len(car)], name[len(car)+1:]
	}
	return "", name
}

// NoTyreTarget: the right tyre pressure differs per car; pressure advice waits for the user's target.
func (g *Game) NoTyreTarget() bool { return true }

// ValuesHint: shown on the setup page instead of values SetupMan can't read.
func (g *Game) ValuesHint() string {
	return "RaceRoom encrypts its setup files, so SetupMan can't show their values. It keeps every version, shows when it changed and which setup you drove with which lap times."
}

// Programs are the game's program file names (lap video's game capture, D-301).
func (g *Game) Programs() []string { return exes }
