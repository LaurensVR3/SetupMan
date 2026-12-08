// Package ams2 supports Automobilista 2 (D-283). AMS2 keeps its setups as encrypted .vts files in one folder
// (Documents\Automobilista 2\savegame\<Steam id>\automobilista 2\vehiclesetups_1_6), named by the game: the
// name packs the car and track, and neither can be read from it. SetupMan keeps and versions the files and
// learns which car and track each one is for from AMS2's live data: a file the game saves or loads while the
// live data shows car C at track T belongs to C at T. Live data comes from AMS2's shared memory (layout.go).
package ams2

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
	"setupman/internal/lastopened"
	"setupman/internal/setup"
)

// SteamAppID is AMS2's id on Steam.
const SteamAppID = "1066890"

// exes: AMS2's program as CrewChief (open source) knows it; not yet read on the rig (R-14, Q-NG4).
var exes = []string{"AMS2AVX.exe", "AMS2.exe"}

const (
	unknownCar   = "unknown"
	unknownTrack = "unknown"
)

type place struct {
	Car   string `json:"car"`
	Track string `json:"track"`
}

type carInfo struct {
	Name  string `json:"name"`
	Class string `json:"class,omitempty"`
}

// learned is kept in learned-ams2.json.
type learned struct {
	Files  map[string]place   `json:"files,omitempty"`  // file name (without .vts) → car and track
	Groups map[string]place   `json:"groups,omitempty"` // the part of the name shared by one car and track
	Cars   map[string]carInfo `json:"cars,omitempty"`   // car id → AMS2's name and class
	Tracks map[string]string  `json:"tracks,omitempty"` // track id → AMS2's name
}

// seen is one moment of live data with a known car and track.
type seen struct {
	at         time.Time
	car, track string
}

// Game is the AMS2 implementation of game.Game.
type Game struct {
	mem gamekit.Memory[learned]

	mu      sync.Mutex
	changed func()
	root    string // the setups folder of the last scan
	seen    []seen // recent live data (the last hours)
	checked time.Time

	live   *acc.Live
	liveMu sync.Mutex
	lv     liveState
}

// New creates the AMS2 game.
func New() *Game {
	g := &Game{mem: gamekit.Memory[learned]{File: "learned-ams2.json"}}
	g.live = acc.NewLive(g.read, exes...)
	return g
}

func (g *Game) ID() string       { return "ams2" }
func (g *Game) Name() string     { return "Automobilista 2" }
func (g *Game) Short() string    { return "AMS2" }
func (g *Game) SetupExt() string { return ".vts" }
func (g *Game) SteamApp() string { return SteamAppID }

// GameNamedReason: SetupMan never writes AMS2's setups folder (game.GameNamedFiles).
func (g *Game) GameNamedReason() string {
	return "AMS2 names its setup files itself and encrypts them. SetupMan keeps every version and shows which setup " +
		"you drove; save, rename and delete AMS2 setups in the game."
}

// StartedAt returns when AMS2's program started (D-147).
func (g *Game) StartedAt() (time.Time, bool) { return gamekit.StartedAt(exes...) }

// OnLearned: the library's function to read the setups folder again (game.Learner).
func (g *Game) OnLearned(changed func()) {
	g.mu.Lock()
	g.changed = changed
	g.mu.Unlock()
}

func (g *Game) notify() {
	g.mu.Lock()
	f := g.changed
	g.mu.Unlock()
	if f != nil {
		f()
	}
}

var reNum = regexp.MustCompile(`^\d+$`)

// Detect: the setups folder of the Steam account that used AMS2 last, in its newest format version.
func (g *Game) Detect() game.Detection {
	var d game.Detection
	if doc := gamekit.Documents(); doc != "" {
		if f := setupsFolder(filepath.Join(doc, "Automobilista 2", "savegame")); f != "" {
			d.Installed, d.Folder = true, f
		} else if gamekit.IsDir(filepath.Join(doc, "Automobilista 2")) {
			d.Installed = true
		}
	}
	if !d.Installed {
		d.Installed, _ = gamekit.SteamGame(SteamAppID)
	}
	return d
}

func setupsFolder(savegame string) string {
	ids, err := os.ReadDir(savegame)
	if err != nil {
		return ""
	}
	type cand struct {
		dir string
		mod time.Time
		ver []int
	}
	var cs []cand
	for _, id := range ids {
		if !id.IsDir() || !reNum.MatchString(id.Name()) {
			continue
		}
		base := filepath.Join(savegame, id.Name(), "automobilista 2")
		es, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range es {
			if !e.IsDir() || !strings.HasPrefix(strings.ToLower(e.Name()), "vehiclesetups") {
				continue
			}
			c := cand{dir: filepath.Join(base, e.Name())}
			if st, err := os.Stat(c.dir); err == nil {
				c.mod = st.ModTime()
			}
			for _, p := range strings.Split(strings.TrimPrefix(strings.ToLower(e.Name()), "vehiclesetups"), "_") {
				if n, err := strconv.Atoi(p); err == nil {
					c.ver = append(c.ver, n)
				}
			}
			cs = append(cs, c)
		}
	}
	if len(cs) == 0 {
		return ""
	}
	newer := func(a, b []int) bool {
		for i := 0; i < len(a) && i < len(b); i++ {
			if a[i] != b[i] {
				return a[i] > b[i]
			}
		}
		return len(a) > len(b)
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if !cs[i].mod.Equal(cs[j].mod) && filepath.Dir(cs[i].dir) != filepath.Dir(cs[j].dir) {
			return cs[i].mod.After(cs[j].mod)
		}
		return newer(cs[i].ver, cs[j].ver)
	})
	return cs[0].dir
}

// ParseSetup: AMS2's setup files are encrypted; a setup is known by its content (setup.ContentPath).
func (g *Game) ParseSetup(content []byte) ([]setup.Field, error) {
	if len(content) < 64 || len(content) > 1<<16 {
		return nil, errors.New("not an AMS2 setup file")
	}
	sum := sha256.Sum256(content)
	return []setup.Field{setup.ContentField(hex.EncodeToString(sum[:]))}, nil
}

// group is the part of a setup file's name that its car and track decide: the game names files
// "ts" + 18 characters, of which the 7 after "ts" and the last 4 are the same for every setup of one car at one
// track (seen in shared setups; rig check R-107). "" = a name of another form.
func group(stem string) string {
	s := strings.ToLower(stem)
	if len(s) != 20 || !strings.HasPrefix(s, "ts") {
		return ""
	}
	return s[:9] + "…" + s[16:]
}

// groupConflict marks a name group whose files were learned at different cars or tracks.
var groupConflict = place{Car: "?", Track: "?"}

// placeOf gives the learned car and track of a file.
func (l learned) placeOf(stem string) (place, bool) {
	if p, ok := l.Files[strings.ToLower(stem)]; ok {
		return p, true
	}
	if k := group(stem); k != "" {
		if p, ok := l.Groups[k]; ok && p != groupConflict {
			return p, true
		}
	}
	return place{}, false
}

// groupSeen: a file of this name group was learned at a place other than p.
func (l learned) groupSeen(k string, p place) bool {
	for stem, fp := range l.Files {
		if fp != p && group(stem) == k {
			return true
		}
	}
	return false
}

// Scan reads the setups folder (read-only, D-07). It first learns from the files saved or loaded during recent
// live data.
func (g *Game) Scan(folder string) (*game.Scan, error) {
	g.mu.Lock()
	g.root = folder
	g.mu.Unlock()
	g.learnFiles(folder)
	l, _ := g.mem.Get("")
	lay := gamekit.FileLayout{
		Layout: gamekit.Layout{
			Ext:   ".vts",
			Parse: g.ParseSetup,
			Hint:  `No setups found. Choose AMS2's setups folder (normally Documents\Automobilista 2\savegame\<number>\automobilista 2\vehiclesetups_1_6).`,
		},
		Depth: 0,
		Place: func(_ []string, file string, s *setup.Setup) (game.Car, game.Track, string) {
			p, ok := l.placeOf(file)
			if !ok {
				p = place{unknownCar, unknownTrack}
			}
			name, brand, class := g.carInfo(l, p.Car)
			return game.Car{ID: p.Car, Name: name, Brand: brand, Class: class}, game.Track{ID: p.Track, Name: g.trackName(l, p.Track)}, ""
		},
	}
	return lay.Scan(folder)
}

// note keeps one moment of live data (the car and track the game shows), for learning setups' cars and tracks.
func (g *Game) note(car, track string, now time.Time) {
	if car == "" || track == "" {
		return
	}
	g.mu.Lock()
	if n := len(g.seen); n == 0 || g.seen[n-1].car != car || g.seen[n-1].track != track || now.Sub(g.seen[n-1].at) > 5*time.Second {
		g.seen = append(g.seen, seen{now, car, track})
	} else {
		g.seen[n-1].at = now
	}
	cut := 0
	for cut < len(g.seen) && now.Sub(g.seen[cut].at) > 6*time.Hour {
		cut++
	}
	g.seen = g.seen[cut:]
	due := now.Sub(g.checked) > 30*time.Second
	if due {
		g.checked = now
	}
	root := g.root
	g.mu.Unlock()
	if due && root != "" {
		go g.learnFiles(root)
	}
}

// at tells the car and track the live data showed around a moment ("" = unknown or not one car and track).
func (g *Game) at(t time.Time) place {
	g.mu.Lock()
	defer g.mu.Unlock()
	var p place
	for i, s := range g.seen {
		start := s.at
		if i > 0 && g.seen[i-1].car == s.car && g.seen[i-1].track == s.track {
			start = g.seen[i-1].at
		}
		if t.Before(start.Add(-90*time.Second)) || t.After(s.at.Add(30*time.Second)) {
			continue
		}
		if p.Car != "" && (p.Car != s.car || p.Track != s.track) {
			return place{} // two cars or tracks close together: not sure
		}
		p = place{s.car, s.track}
	}
	return p
}

// learnFiles learns the car and track of files saved or loaded while the live data showed one car at one track.
// When the game opens many files at once (listing them), the openings say nothing.
func (g *Game) learnFiles(root string) {
	es, err := os.ReadDir(root)
	if err != nil {
		return
	}
	type ev struct {
		stem string
		at   time.Time
	}
	var saved, opened []ev
	cutoff := time.Now().Add(-6 * time.Hour)
	for _, e := range es {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".vts") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		stem := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		if fi.ModTime().After(cutoff) {
			saved = append(saved, ev{stem, fi.ModTime()})
		}
		if t, ok := lastopened.Time(fi); ok && t.After(cutoff) && t.After(fi.ModTime().Add(2*time.Second)) {
			opened = append(opened, ev{stem, t})
		}
	}
	sort.Slice(opened, func(i, j int) bool { return opened[i].at.Before(opened[j].at) })
	var use []ev
	use = append(use, saved...)
	for i, o := range opened {
		n := 0
		for _, p := range opened {
			if d := p.at.Sub(o.at); d > -5*time.Second && d < 5*time.Second {
				n++
			}
		}
		if n <= 8 {
			use = append(use, opened[i])
		}
	}
	places := make([]place, len(use))
	any := false
	for i, e := range use {
		places[i] = g.at(e.at)
		any = any || places[i].Car != ""
	}
	if !any {
		return
	}
	news := g.update(func(l *learned) bool {
		changed := false
		for i, e := range use {
			p := places[i]
			if p.Car == "" {
				continue
			}
			if l.Files[e.stem] != p {
				l.Files[e.stem], changed = p, true
			}
			if k := group(e.stem); k != "" && l.Groups[k] != p && l.Groups[k] != groupConflict {
				if l.groupSeen(k, p) {
					// files of this name group were learned at another car or track: the group guess doesn't
					// hold for these names, so the group places nothing (only files learned one by one)
					p = groupConflict
				}
				l.Groups[k], changed = p, true
			}
		}
		return changed
	})
	if news {
		g.notify()
	}
}

// update changes the learned data; true = changed (and saved).
func (g *Game) update(f func(l *learned) bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	cur, _ := g.mem.Get("")
	l := learned{Files: map[string]place{}, Groups: map[string]place{}, Cars: map[string]carInfo{}, Tracks: map[string]string{}}
	for k, v := range cur.Files {
		l.Files[k] = v
	}
	for k, v := range cur.Groups {
		l.Groups[k] = v
	}
	for k, v := range cur.Cars {
		l.Cars[k] = v
	}
	for k, v := range cur.Tracks {
		l.Tracks[k] = v
	}
	if !f(&l) {
		return false
	}
	return g.mem.Set("", l)
}

// learnNames keeps AMS2's names for a car and a track.
func (g *Game) learnNames(car string, ci carInfo, track, trackName string) {
	if car == "" || ci.Name == "" {
		return
	}
	g.update(func(l *learned) bool {
		changed := false
		if l.Cars[car] != ci {
			l.Cars[car], changed = ci, true
		}
		if track != "" && trackName != "" && l.Tracks[track] != trackName {
			l.Tracks[track], changed = trackName, true
		}
		return changed
	})
}

// CarInfo names a car.
func (g *Game) CarInfo(id string) (name, brand, class string) {
	l, _ := g.mem.Get("")
	return g.carInfo(l, id)
}

func (g *Game) carInfo(l learned, id string) (name, brand, class string) {
	if id == unknownCar {
		return "Car not known yet", "?", "Cars"
	}
	if c, ok := l.Cars[id]; ok && c.Name != "" {
		class = c.Class
		if class == "" {
			class = "Cars"
		}
		return c.Name, strings.Fields(c.Name + " ?")[0], class
	}
	name = gamekit.Words(id)
	return name, strings.Fields(name + " ?")[0], "Cars"
}

// TrackName names a track.
func (g *Game) TrackName(id string) string {
	l, _ := g.mem.Get("")
	return g.trackName(l, id)
}

func (g *Game) trackName(l learned, id string) string {
	if id == unknownTrack {
		return "Track not known yet"
	}
	if n, ok := l.Tracks[id]; ok && n != "" {
		return n
	}
	t, v, _ := strings.Cut(id, ".")
	if v == "" {
		return gamekit.Words(t)
	}
	return gamekit.Words(t) + " – " + gamekit.Words(v)
}

var reNotAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(reNotAlnum.ReplaceAllString(strings.ToLower(s), "_"), "_")
}

// trackID is SetupMan's id of a track layout: AMS2's location and variation as slugs ("interlagos.historic_1976").
func trackID(location, variation string) string {
	if variation == "" {
		return slug(location)
	}
	return slug(location) + "." + slug(variation)
}

// NoTyreTarget: the right tyre pressure differs per car; pressure advice waits for the user's target.
func (g *Game) NoTyreTarget() bool { return true }

// ValuesHint: shown on the setup page instead of values SetupMan can't read.
func (g *Game) ValuesHint() string {
	return "AMS2 encrypts its setup files, so SetupMan can't show their values. It keeps every version, shows when it changed and which setup you drove with which lap times."
}

// Programs are the game's program file names (lap video's game capture, D-301).
func (g *Game) Programs() []string { return exes }
