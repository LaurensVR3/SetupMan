package library

// Saved data packs (Q-DP5, Q-FB2): what the user chose for a pack, not the ZIP. A saved pack holds setups
// and laps picked by hand, rules ("my fastest lap on every track", "all my setups for this car"), or
// both. Every export takes the newest data and can say what changed since the last one.

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"setupman/internal/datapack"
	"setupman/internal/game"
)

// Kinds of PackRule.
const (
	RuleFastest = "fastest" // the fastest own lap of every car on every track (or of one car, one track)
	RuleCar     = "car"     // every own setup of a car (or of a car on one track)
)

// PackRule stands for setups or laps that are looked up at every export.
type PackRule struct {
	Kind  string `json:"kind"`
	Game  string `json:"game"`
	Car   string `json:"car"`   // "" = every car (only RuleFastest)
	Track string `json:"track"` // "" = every track
	// RuleCar: as in PackSetupReq
	Telemetry string `json:"telemetry,omitempty"`
	LapTimes  bool   `json:"lapTimes,omitempty"`
	History   bool   `json:"history,omitempty"`
	Note      bool   `json:"note,omitempty"`
}

// PackDef is a saved data pack.
type PackDef struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Updated  time.Time  `json:"updated"`
	Exported *time.Time `json:"exported,omitempty"`
	PackRequest
	// Items of the last export, to say what changed since
	Items []PackItem `json:"items,omitempty"`
}

// PackItem is one thing in an exported pack.
type PackItem struct {
	Key   string `json:"key"` // "s12" a setup, "l5:3" a lap
	Ver   int64  `json:"ver"` // a setup's newest version
	Label string `json:"label"`
}

// PackChanges is what differs from the last export.
type PackChanges struct {
	Added   []string `json:"added"`
	Updated []string `json:"updated"`
	Removed []string `json:"removed"`
}

const (
	packDefsKey = "pack-defs"
	maxPackDefs = 100
)

var packDefsMu sync.Mutex

// PackDefs lists the saved packs, the one changed last first.
func (l *Library) PackDefs() ([]PackDef, error) {
	if l.db == nil {
		return nil, ErrNoHistory
	}
	v, err := l.GetSaved(packDefsKey)
	if err != nil {
		return nil, err
	}
	out := []PackDef{}
	if v != "" {
		if err := json.Unmarshal([]byte(v), &out); err != nil {
			return nil, fmt.Errorf("the saved data packs could not be read: %w", err)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

func (l *Library) savePackDefs(list []PackDef) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return l.SetSaved(packDefsKey, string(b))
}

// PackDef returns one saved pack.
func (l *Library) PackDef(id string) (*PackDef, error) {
	list, err := l.PackDefs()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, errors.New("this saved data pack no longer exists")
}

// SavePackDef stores a pack (a new one when its id is ""). What was exported last stays.
func (l *Library) SavePackDef(d PackDef) (*PackDef, error) {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || len([]rune(d.Name)) > 60 {
		return nil, errors.New("a data pack name has 1 to 60 characters")
	}
	if len(d.Setups) > 2000 || len(d.Laps) > 2000 || len(d.Rules) > 200 {
		return nil, errors.New("this data pack holds too many items")
	}
	for _, r := range d.Rules {
		if err := l.checkRule(r); err != nil {
			return nil, err
		}
	}
	packDefsMu.Lock()
	defer packDefsMu.Unlock()
	list, err := l.PackDefs()
	if err != nil {
		return nil, err
	}
	d.Updated = time.Now()
	if d.ID == "" {
		if len(list) >= maxPackDefs {
			return nil, errors.New("SetupMan keeps at most 100 data packs; delete one first")
		}
		d.ID, d.Exported, d.Items = datapack.NewID(), nil, nil
		list = append(list, d)
		return &d, l.savePackDefs(list)
	}
	for i := range list {
		if list[i].ID == d.ID {
			d.Exported, d.Items = list[i].Exported, list[i].Items
			list[i] = d
			return &d, l.savePackDefs(list)
		}
	}
	return nil, errors.New("this saved data pack no longer exists")
}

// DeletePackDef forgets a saved pack; setups, laps and exported files stay.
func (l *Library) DeletePackDef(id string) error {
	packDefsMu.Lock()
	defer packDefsMu.Unlock()
	list, err := l.PackDefs()
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ID == id {
			return l.savePackDefs(append(list[:i], list[i+1:]...))
		}
	}
	return errors.New("this saved data pack no longer exists")
}

// NotePackExport remembers what a saved pack held when it was exported.
func (l *Library) NotePackExport(id string, items []PackItem) error {
	packDefsMu.Lock()
	defer packDefsMu.Unlock()
	list, err := l.PackDefs()
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ID == id {
			now := time.Now()
			list[i].Exported, list[i].Items = &now, items
			return l.savePackDefs(list)
		}
	}
	return nil
}

func (l *Library) checkRule(r PackRule) error {
	g := l.game(r.Game)
	if g == nil || (r.Kind != RuleFastest && r.Kind != RuleCar) || r.Kind == RuleCar && r.Car == "" {
		return errors.New("this data pack holds a rule SetupMan doesn't know")
	}
	if r.Kind == RuleCar && game.ReadOnlyReason(g) != "" {
		return errors.New(game.Short(g) + " setups can't be put in a data pack")
	}
	return nil
}

// expandRules turns a request's rules into the setups and laps they stand for now. What was picked by
// hand keeps its own options.
func (l *Library) expandRules(req PackRequest) (PackRequest, error) {
	out := req
	out.Rules = nil
	out.Setups = append([]PackSetupReq(nil), req.Setups...)
	out.Laps = append([]PackLapReq(nil), req.Laps...)
	have := map[int64]bool{}
	for _, s := range req.Setups {
		have[s.ID] = true
	}
	for _, r := range req.Rules {
		if err := l.checkRule(r); err != nil {
			return out, err
		}
		fits := func(car, track string) bool {
			return (r.Car == "" || strings.EqualFold(r.Car, car)) && (r.Track == "" || strings.EqualFold(r.Track, track))
		}
		if r.Kind == RuleFastest {
			best, err := l.BestLaps(r.Game)
			if err != nil {
				return out, err
			}
			for _, b := range best {
				if fits(b.Car, b.Track) {
					out.Laps = append(out.Laps, PackLapReq{FileID: b.FileID, N: b.N})
				}
			}
			continue
		}
		all, err := l.db.SetupsForGame(r.Game)
		if err != nil {
			return out, err
		}
		for _, s := range all {
			if s.Ext == "" && !have[s.ID] && fits(s.Car, s.Track) {
				have[s.ID] = true
				out.Setups = append(out.Setups, PackSetupReq{ID: s.ID, Telemetry: r.Telemetry, LapTimes: r.LapTimes, History: r.History, Note: r.Note})
			}
		}
	}
	return out, nil
}

// packItems lists what a choice holds.
func (l *Library) packItems(c *packChoice) []PackItem {
	out := []PackItem{}
	for _, s := range c.setups {
		it := PackItem{Key: fmt.Sprintf("s%d", s.ID), Label: s.Name}
		if _, track := l.packNames(s.Game, s.Car, s.Track); track != "" {
			it.Label += " (" + track + ")"
		}
		if v, err := l.db.LatestVersion(s.ID); err == nil && v != nil {
			it.Ver = v.ID
		}
		out = append(out, it)
	}
	for _, pl := range c.laps {
		car, track := l.packNames(pl.file.Game, pl.file.Car, pl.file.Track)
		out = append(out, PackItem{Key: fmt.Sprintf("l%d:%d", pl.lap.FileID, pl.lap.N),
			Label: fmt.Sprintf("%s · %s · %s", lapText(pl.lap.LapMs), track, car)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func lapText(ms int) string {
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

// packChanges compares with the last export.
func packChanges(old, now []PackItem) PackChanges {
	ch := PackChanges{Added: []string{}, Updated: []string{}, Removed: []string{}}
	was := map[string]PackItem{}
	for _, it := range old {
		was[it.Key] = it
	}
	for _, it := range now {
		o, ok := was[it.Key]
		switch {
		case !ok:
			ch.Added = append(ch.Added, it.Label)
		case o.Ver != it.Ver:
			ch.Updated = append(ch.Updated, it.Label)
		}
		delete(was, it.Key)
	}
	for _, it := range old {
		if _, gone := was[it.Key]; gone {
			ch.Removed = append(ch.Removed, it.Label)
		}
	}
	return ch
}

// PackItems lists what a request holds now (remembered when a saved pack is exported).
func (l *Library) PackItems(req PackRequest) ([]PackItem, error) {
	c, err := l.choosePack(req)
	if err != nil {
		return nil, err
	}
	return l.packItems(c), nil
}

// PackSource is what can be put in a pack: the own setups per game, car and track.
type PackSource struct {
	Game  string          `json:"game"`
	Short string          `json:"short"`
	Tele  bool            `json:"telemetry"` // the game's laps can go along
	Cars  []PackSourceCar `json:"cars"`
}

// PackSourceCar is a car with its tracks.
type PackSourceCar struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Tracks []PackSourceTrack `json:"tracks"`
}

// PackSourceTrack is a track with the own setups for it.
type PackSourceTrack struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Setups []Choice `json:"setups"`
}

// PackSources lists everything that can be put in a pack.
func (l *Library) PackSources() ([]PackSource, error) {
	if l.db == nil {
		return nil, ErrNoHistory
	}
	out := []PackSource{}
	for _, g := range l.games {
		if game.ReadOnlyReason(g) != "" || !l.isVisible(g.ID()) {
			continue
		}
		src := PackSource{Game: g.ID(), Short: game.Short(g), Tele: hasTelemetry(g) && !logsWithoutClock(g), Cars: []PackSourceCar{}}
		all, err := l.db.SetupsForGame(g.ID())
		if err != nil {
			return nil, err
		}
		cars := map[string]int{}
		tracks := map[string]int{}
		for _, s := range all {
			if s.Ext != "" {
				continue
			}
			carName, trackName := l.packNames(s.Game, s.Car, s.Track)
			ck := strings.ToLower(s.Car)
			ci, ok := cars[ck]
			if !ok {
				ci = len(src.Cars)
				cars[ck] = ci
				src.Cars = append(src.Cars, PackSourceCar{ID: s.Car, Name: carName})
			}
			tk := ck + "|" + strings.ToLower(s.Track)
			ti, ok := tracks[tk]
			if !ok {
				ti = len(src.Cars[ci].Tracks)
				tracks[tk] = ti
				src.Cars[ci].Tracks = append(src.Cars[ci].Tracks, PackSourceTrack{ID: strings.ToLower(s.Track), Name: trackName})
			}
			t := &src.Cars[ci].Tracks[ti]
			t.Setups = append(t.Setups, Choice{ID: s.ID, Name: s.Name})
		}
		low := strings.ToLower
		sort.Slice(src.Cars, func(i, j int) bool { return low(src.Cars[i].Name) < low(src.Cars[j].Name) })
		for _, c := range src.Cars {
			sort.Slice(c.Tracks, func(i, j int) bool { return low(c.Tracks[i].Name) < low(c.Tracks[j].Name) })
			for _, t := range c.Tracks {
				sort.Slice(t.Setups, func(i, j int) bool { return low(t.Setups[i].Name) < low(t.Setups[j].Name) })
			}
		}
		out = append(out, src)
	}
	return out, nil
}

// logsWithoutClock: the game's logs have no lap clock, so single laps can't be cut out of them (AC EVO).
func logsWithoutClock(g game.Game) bool {
	_, ok := g.(game.TelemetryNamer)
	return ok
}
