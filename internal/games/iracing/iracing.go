// Package iracing supports iRacing (D-281): setups are .sto files in Documents\iRacing\setups\<car>\, in any
// subfolders the driver made. They are encrypted by iRacing, so SetupMan keeps, versions and manages them, and
// learns their values from iRacing itself (values.go). Live data comes from iRacing's own shared memory
// ("irsdk", irsdk.go); SetupMan records laps and telemetry from it.
package iracing

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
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

// SteamAppID is iRacing's id on Steam (only for its logo; most drivers install iRacing without Steam).
const SteamAppID = "266410"

// exes: iRacing's simulator program as CrewChief (open source) knows it. Not yet read on the rig: R-14, Q-NG4.
// The UI (iRacingUI.exe) runs without a session and shares no live data, so it doesn't count.
var exes = []string{"iRacingSim64DX11.exe"}

// carInfo and trackPlace are names learned from iRacing's session text (live and telemetry files).
type carInfo struct {
	Name  string `json:"name"`
	Class string `json:"class,omitempty"`
}

type trackPlace struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
	Lat     string `json:"lat,omitempty"`
	Lon     string `json:"lon,omitempty"`
}

// learned is everything kept in learned-iracing.json.
type learned struct {
	Setups map[string]stored     `json:"setups,omitempty"` // file content key → values
	Cars   map[string]carInfo    `json:"cars,omitempty"`   // car folder (CarPath) → name, class
	Tracks map[string]trackPlace `json:"tracks,omitempty"` // iRacing's track name ("spa up") → readable name, place
	Files  map[string]int64      `json:"files,omitempty"`  // telemetry files already read: name → size
}

// Game is the iRacing implementation of game.Game.
type Game struct {
	mem gamekit.Memory[learned] // one entry, "" (kept as one JSON object)

	mu      sync.Mutex
	changed func() // the library's: read the setups folder again (game.Learner)
	root    string // the setups folder of the last scan

	live   *acc.Live
	liveMu sync.Mutex
	lv     liveState
}

// New creates the iRacing game.
func New() *Game {
	g := &Game{mem: gamekit.Memory[learned]{File: "learned-iracing.json"}}
	g.live = acc.NewLive(g.read, exes...)
	return g
}

func (g *Game) ID() string       { return "iracing" }
func (g *Game) Name() string     { return "iRacing" }
func (g *Game) Short() string    { return "iRacing" }
func (g *Game) SetupExt() string { return ".sto" }
func (g *Game) SteamApp() string { return SteamAppID }

// StartedAt returns when iRacing's simulator started (D-147).
func (g *Game) StartedAt() (time.Time, bool) { return gamekit.StartedAt(exes...) }

// OnLearned: the library's function to read the setups folder again (game.Learner).
func (g *Game) OnLearned(changed func()) {
	g.mu.Lock()
	g.changed = changed
	g.mu.Unlock()
	go g.learnTelemetryFiles()
}

func (g *Game) notify() {
	g.mu.Lock()
	f := g.changed
	g.mu.Unlock()
	if f != nil {
		f()
	}
}

// iracingDir is Documents\iRacing ("" = not there).
func iracingDir() string {
	d := gamekit.Documents()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "iRacing")
}

// Detect: iRacing makes Documents\iRacing\setups (it is not always a Steam game).
func (g *Game) Detect() game.Detection {
	var d game.Detection
	if dir := iracingDir(); dir != "" {
		if f := filepath.Join(dir, "setups"); gamekit.IsDir(f) {
			d.Installed, d.Folder = true, f
		}
	}
	if !d.Installed {
		d.Installed, _ = gamekit.SteamGame(SteamAppID)
	}
	return d
}

// telemetryDir is where iRacing writes its .ibt files.
func telemetryDir() string {
	if dir := iracingDir(); dir != "" {
		return filepath.Join(dir, "telemetry")
	}
	return ""
}

// ParseSetup gives a setup's fields: its values as learned from iRacing (values.go) and its notes.
func (g *Game) ParseSetup(content []byte) ([]setup.Field, error) {
	if !isSto(content) {
		return nil, errNotSto
	}
	var vals []entry
	k := contentKey(content)
	if l, ok := g.mem.Get(""); ok {
		if s, ok := l.Setups[k]; ok {
			vals = s.Values
		}
	}
	// the file's content decides its fingerprint, so values learned later never make it look changed
	return append(fieldsOf(vals, stoNotes(content)), setup.ContentField(k)), nil
}

type parseError string

func (e parseError) Error() string { return string(e) }

const errNotSto = parseError("not an iRacing setup file")

// Scan reads the setups folder (read-only, D-07): first the setup pages iRacing's garage exported (their values
// belong to the .sto of the same name), then every .sto per car, with the track from its folders and name.
func (g *Game) Scan(folder string) (*game.Scan, error) {
	g.mu.Lock()
	g.root = folder
	g.mu.Unlock()
	g.learnExports(folder)
	lay := gamekit.TreeLayout{
		Layout: gamekit.Layout{
			Ext:   ".sto",
			Parse: g.ParseSetup,
			Car: func(id string) game.Car {
				name, brand, class := g.CarInfo(id)
				return game.Car{Name: name, Brand: brand, Class: class}
			},
			Skip: map[string]string{
				".htm":  "", // the garage's exported page: its values are shown with the setup of the same name
				".html": "web page",
				".zip":  "archive (unpack it into the car's folder to use the setups)",
				".txt":  "text file",
			},
			Hint: `No setups found. Choose iRacing's setups folder, which holds one folder per car (normally Documents\iRacing\setups).`,
		},
		TrackOf: trackOfSetup,
	}
	return lay.Scan(folder)
}

// update changes the learned data under the lock of Memory's single entry; it reports whether anything changed.
func (g *Game) update(f func(l *learned) bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	cur, _ := g.mem.Get("")
	// copies of the maps: the kept ones must not change before Set compares them (values are replaced, never
	// changed in place)
	l := learned{Setups: make(map[string]stored, len(cur.Setups)), Cars: make(map[string]carInfo, len(cur.Cars)),
		Tracks: make(map[string]trackPlace, len(cur.Tracks)), Files: make(map[string]int64, len(cur.Files))}
	for k, v := range cur.Setups {
		l.Setups[k] = v
	}
	for k, v := range cur.Cars {
		l.Cars[k] = v
	}
	for k, v := range cur.Tracks {
		l.Tracks[k] = v
	}
	for k, v := range cur.Files {
		l.Files[k] = v
	}
	if !f(&l) {
		return false
	}
	return g.mem.Set("", l)
}

// keepValues stores the values of one setup content when they are new; true = changed.
func (g *Game) keepValues(k string, s stored, replace func(old stored) bool) bool {
	return g.update(func(l *learned) bool {
		old, ok := l.Setups[k]
		if ok && sameValues(old.Values, s.Values) && old.Car == s.Car {
			return false
		}
		if ok && replace != nil && !replace(old) {
			return false
		}
		l.Setups[k] = s
		return true
	})
}

func sameValues(a, b []entry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// learnExports reads the setup pages iRacing's garage exported (<name>.htm next to <name>.sto). A page older
// than its setup describes an earlier save and is not used.
func (g *Game) learnExports(root string) {
	news := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".htm") {
			return nil
		}
		sto := strings.TrimSuffix(p, filepath.Ext(p)) + ".sto"
		hi, err1 := d.Info()
		si, err2 := os.Stat(sto)
		if err1 != nil || err2 != nil || hi.Size() > 1<<20 || hi.ModTime().Before(si.ModTime().Add(-5*time.Second)) {
			return nil
		}
		page, err := lastopened.ReadFile(p) // the game's folder: read without changing its last-opened time (D-147)
		if err != nil {
			return nil
		}
		car, track, vals := fromExport(page)
		if len(vals) == 0 {
			return nil
		}
		content, err := lastopened.ReadFile(sto)
		if err != nil {
			return nil
		}
		s := stored{Car: car, Track: track, Source: "export", Seen: hi.ModTime().UTC().Truncate(time.Second), Values: vals}
		if g.keepValues(contentKey(content), s, nil) {
			news = true
		}
		return nil
	})
	if news {
		log.Printf("game iRacing: setup values read from the garage's exported pages")
	}
}

// findSetups returns the paths of the setup files of a car with this file name (any subfolder).
func (g *Game) findSetups(car, name string) []string {
	g.mu.Lock()
	root := g.root
	g.mu.Unlock()
	if root == "" {
		root = g.Detect().Folder
	}
	if root == "" || car == "" || name == "" {
		return nil
	}
	name = strings.ToLower(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(car)), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.ToLower(d.Name()) == name {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// learnSession keeps what one session text tells: names of cars and the track, and the values of the setup
// loaded (when it is unchanged since loading). before: only setup files saved before this moment can be the
// one described (telemetry files of past sessions); zero = now (live). Returns whether setup values changed.
func (g *Game) learnSession(m Map, source string, before time.Time) bool {
	if m == nil {
		return false
	}
	g.learnNames(m)
	di := m.Map("DriverInfo")
	name, modified, load := di.Str("DriverSetupName"), di.Str("DriverSetupIsModified"), strings.ToLower(di.Str("DriverSetupLoadTypeName"))
	cs := m.Map("CarSetup")
	car := playerCar(m)
	if name == "" || modified != "0" || cs == nil || car == "" || (load != "" && load != "user") {
		return false
	}
	vals := fromCarSetup(cs)
	if len(vals) == 0 {
		return false
	}
	paths := g.findSetups(car, name)
	var keys []string
	for _, p := range paths {
		if st, err := os.Stat(p); err != nil || (!before.IsZero() && !st.ModTime().Before(before)) {
			continue // changed since that session: the values may be of an earlier save
		}
		b, err := lastopened.ReadFile(p)
		if err != nil {
			continue
		}
		k := contentKey(b)
		if len(keys) == 0 || keys[len(keys)-1] != k {
			keys = append(keys, k)
		}
	}
	if len(keys) != 1 {
		return false // not found, or several different files of that name: can't tell which was loaded
	}
	seen := time.Now().UTC().Truncate(time.Second)
	if !before.IsZero() {
		seen = before.UTC()
	}
	s := stored{Car: car, Track: m.PathStr("WeekendInfo", "TrackName"), Source: source, Seen: seen, Values: vals}
	return g.keepValues(keys[0], s, func(old stored) bool {
		// a past session's file never replaces values learned later or from the garage's own page
		return source != "telemetry" || (old.Source == "telemetry" && old.Seen.Before(s.Seen))
	})
}

// playerCar is the player's car folder name from a session text.
func playerCar(m Map) string {
	di := m.Map("DriverInfo")
	idx := di.Str("DriverCarIdx")
	for _, d := range di.List("Drivers") {
		if d.Str("CarIdx") == idx {
			return d.Str("CarPath")
		}
	}
	return ""
}

// learnNames keeps the readable names of every car in the session and of the track.
func (g *Game) learnNames(m Map) {
	wi := m.Map("WeekendInfo")
	track := wi.Str("TrackName")
	tp := trackPlace{Name: wi.Str("TrackDisplayName"), Country: wi.Str("TrackCountry"),
		Lat: strings.TrimSuffix(wi.Str("TrackLatitude"), " m"), Lon: strings.TrimSuffix(wi.Str("TrackLongitude"), " m")}
	if c := wi.Str("TrackConfigName"); c != "" && tp.Name != "" {
		tp.Name += " – " + c
	}
	apply := func(l *learned) bool {
		changed := false
		if track != "" && tp.Name != "" && l.Tracks[track] != tp {
			l.Tracks[track], changed = tp, true
		}
		for _, d := range m.Map("DriverInfo").List("Drivers") {
			path, name := d.Str("CarPath"), d.Str("CarScreenName")
			if path == "" || name == "" || d.Str("CarIsPaceCar") == "1" {
				continue
			}
			ci := carInfo{Name: name, Class: d.Str("CarClassShortName")}
			if l.Cars[path] != ci {
				l.Cars[path], changed = ci, true
			}
		}
		return changed
	}
	// usually nothing is new (the session text is read again at every change): look before copying
	cur, _ := g.mem.Get("")
	probe := learned{Cars: map[string]carInfo{}, Tracks: map[string]trackPlace{}}
	if t, ok := cur.Tracks[track]; ok {
		probe.Tracks[track] = t
	}
	for _, d := range m.Map("DriverInfo").List("Drivers") {
		if c, ok := cur.Cars[d.Str("CarPath")]; ok {
			probe.Cars[d.Str("CarPath")] = c
		}
	}
	if apply(&probe) {
		g.update(apply)
	}
}

// learnTelemetryFiles reads the session text of iRacing's telemetry files not read before (names, setup values).
func (g *Game) learnTelemetryFiles() {
	dir := telemetryDir()
	if dir == "" {
		return
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	l, _ := g.mem.Get("")
	news := false
	done := map[string]int64{}
	for _, e := range es {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".ibt") {
			continue
		}
		info, err := e.Info()
		if err != nil || l.Files[e.Name()] == info.Size() {
			continue
		}
		if time.Since(info.ModTime()) < time.Minute {
			continue // still being written
		}
		ibt, err := readIBTFile(filepath.Join(dir, e.Name()))
		if err == nil {
			start := ibt.Start
			if start.IsZero() {
				start = info.ModTime()
			}
			if g.learnSession(ibt.Session, "telemetry", start) {
				news = true
			}
		}
		done[e.Name()] = info.Size()
	}
	if len(done) > 0 { // one write for all files read
		g.update(func(l *learned) bool {
			for name, size := range done {
				l.Files[name] = size
			}
			return true
		})
	}
	if news {
		log.Printf("game iRacing: setup values read from iRacing's telemetry files")
		g.notify()
	}
}

// CarInfo names a car folder: from iRacing's session texts, else from the folder name.
func (g *Game) CarInfo(id string) (name, brand, class string) {
	if l, ok := g.mem.Get(""); ok {
		if c, ok := l.Cars[id]; ok && c.Name != "" {
			// the session's class is the series' ("IMSA23", "GT3 Class 5"): the table's stays the same
			class = c.Class
			if t, ok := carNames[id]; ok {
				class = t.class
			}
			if class == "" {
				class = "Cars"
			}
			return c.Name, carBrand(c.Name), class
		}
	}
	if c, ok := carNames[id]; ok {
		return c.name, carBrand(c.name), c.class
	}
	name = carWords(id)
	return name, strings.Fields(name + " ?")[0], "Cars"
}

// carWords makes a readable name from a car folder: "porsche992rgt3" → "Porsche 992 R GT3" is not possible
// without iRacing's list, so letters and digits are only split: "Porsche 992rgt3".
func carWords(id string) string {
	id = strings.ReplaceAll(id, "/", " ")
	var b strings.Builder
	prevDigit := false
	for i, r := range id {
		digit := r >= '0' && r <= '9'
		if i > 0 && digit && !prevDigit && id[i-1] != ' ' {
			b.WriteRune(' ')
		}
		b.WriteRune(r)
		prevDigit = digit
	}
	return gamekit.Words(b.String())
}

// TrackName names a track: a setups track (table), or a session track as iRacing named it.
func (g *Game) TrackName(id string) string {
	if n := tableTrackName(id); n != "" {
		return n
	}
	if id == "any" {
		return "Any track"
	}
	if l, ok := g.mem.Get(""); ok {
		if t, ok := l.Tracks[id]; ok && t.Name != "" {
			return t.Name
		}
	}
	return wordsName(id)
}

// TrackPlace: where a session track is, as iRacing's session text says.
func (g *Game) TrackPlace(id string) (country, lat, lon string) {
	if l, ok := g.mem.Get(""); ok {
		if t, ok := l.Tracks[id]; ok {
			if _, err := strconv.ParseFloat(t.Lat, 64); err == nil {
				return t.Country, t.Lat, t.Lon
			}
			return t.Country, "", ""
		}
	}
	return "", "", ""
}

// SetupCar: iRacing's setup files don't say their car in readable form; the folder does (the library uses it).
func (g *Game) SetupCar(fields []setup.Field) string { return "" }

// NoTyreTarget: the right tyre pressure differs per car; pressure advice waits for the user's target.
func (g *Game) NoTyreTarget() bool { return true }

// ValuesHint: shown on the setup page instead of values SetupMan can't read.
func (g *Game) ValuesHint() string {
	return "iRacing encrypts its setup files, so SetupMan can't read this version's values itself. It shows them once iRacing has: click Export in iRacing's garage after saving (SetupMan reads the page it writes next to the setup), or drive with the setup unchanged."
}

// carBrand is the first word of a car's name, without iRacing's "[Legacy]" mark.
func carBrand(name string) string {
	return strings.Fields(strings.TrimSpace(strings.TrimPrefix(name, "[Legacy]")) + " ?")[0]
}

// TrackFolder: a setup for any track goes straight into the car's folder, others into a folder named after the
// track, as drivers sort them (D-281).
func (g *Game) TrackFolder(id string) string {
	if id == "any" {
		return ""
	}
	if n := tableTrackName(id); n != "" {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(`<>:"/\|?*`, r) {
				return ' '
			}
			return r
		}, n)
	}
	return id
}

// Programs are the game's program file names (lap video's game capture, D-301).
func (g *Game) Programs() []string { return exes }
