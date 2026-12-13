package library

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"setupman/internal/history"
	"setupman/internal/naming"
	"setupman/internal/store"
	"setupman/internal/telemetry"
)

// LapStats sums up laps (spec D-44, D-48).
type LapStats struct {
	Laps       int     `json:"laps"`       // all recorded laps
	Clean      int     `json:"clean"`      // valid laps that are not out-laps, in-laps or stops
	BestMs     int     `json:"bestMs"`     // best valid lap ever (0 = none)
	AvgMs      int     `json:"avgMs"`      // average of clean laps (0 = none)
	FuelPerLap float64 `json:"fuelPerLap"` // average fuel of clean laps with a known fuel use
	FuelLaps   int     `json:"fuelLaps"`
	// Track temperature range of the clean laps (D-141), when the game reported it.
	RoadMin  float64 `json:"roadMin,omitempty"`
	RoadMax  float64 `json:"roadMax,omitempty"`
	HasTemps bool    `json:"hasTemps,omitempty"`
}

// VersionLaps is LapStats for one setup version.
type VersionLaps struct {
	VersionID int64 `json:"versionId"`
	Seq       int   `json:"seq"`
	LapStats
}

// LapPoint is one clean lap for the lap time vs track temperature graph (D-48).
type LapPoint struct {
	RoadTemp float64 `json:"roadTemp"`
	AirTemp  float64 `json:"airTemp"`
	LapMs    int     `json:"lapMs"`
	Seq      int     `json:"seq"` // setup version
}

// SetupLaps is the lap-times part of the setup page.
type SetupLaps struct {
	Overall  LapStats        `json:"overall"`
	Versions []VersionLaps   `json:"versions"` // newest version first
	Sessions []store.Session `json:"sessions"`
	Points   []LapPoint      `json:"points"`
	// Everything above is of one track: lap times, averages and fuel never mix tracks (Q-AC1).
	Track  string         `json:"track"`
	Tracks []SetupTrackVw `json:"tracks"` // every track driven with this setup
	// CanCopy: the track isn't the setup's own, so a copy for it can be made
	CanCopy bool `json:"canCopy"`
}

// SetupTrackVw is a track a setup was driven on.
type SetupTrackVw struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Laps int    `json:"laps"`
}

func statsOf(laps []store.Lap) LapStats {
	var s LapStats
	var sum, fuel float64
	for _, l := range laps {
		s.Laps++
		if l.Valid && (s.BestMs == 0 || l.LapMs < s.BestMs) {
			s.BestMs = l.LapMs
		}
		if l.Valid && !l.Pit {
			s.Clean++
			sum += float64(l.LapMs)
			if l.HasTemps {
				if !s.HasTemps || l.Road < s.RoadMin {
					s.RoadMin = l.Road
				}
				if !s.HasTemps || l.Road > s.RoadMax {
					s.RoadMax = l.Road
				}
				s.HasTemps = true
			}
		}
		if !l.Pit && l.FuelUsed > 0 {
			s.FuelLaps++
			fuel += l.FuelUsed
		}
	}
	if s.Clean > 0 {
		s.AvgMs = int(sum/float64(s.Clean) + 0.5)
	}
	if s.FuelLaps > 0 {
		s.FuelPerLap = fuel / float64(s.FuelLaps)
	}
	return s
}

// SetupLapTimes returns the recorded laps of a setup on its own track, per version; when it was
// never driven there (AC's setups for any track), on the track it was last driven on.
func (l *Library) SetupLapTimes(setupID int64) (SetupLaps, error) {
	return l.SetupLapTimesOn(setupID, "")
}

// SetupLapTimesOn is SetupLapTimes for one track ("" = the setup's own).
func (l *Library) SetupLapTimesOn(setupID int64, track string) (SetupLaps, error) {
	out := SetupLaps{Versions: []VersionLaps{}, Sessions: []store.Session{}, Points: []LapPoint{}, Tracks: []SetupTrackVw{}}
	if l.db == nil {
		return out, nil
	}
	s, err := l.db.Setup(setupID)
	if err != nil {
		return out, err
	}
	if s == nil {
		return out, history.ErrNotFound
	}
	driven, err := l.db.TracksOfSetup(setupID)
	if err != nil {
		return out, err
	}
	own := false
	for _, t := range driven {
		_, name := l.readableNames(s.Game, s.Car, t.Track)
		out.Tracks = append(out.Tracks, SetupTrackVw{ID: t.Track, Name: name, Laps: t.Laps})
		own = own || strings.EqualFold(t.Track, s.Track)
	}
	if track == "" {
		track = s.Track
		if !own && len(driven) > 0 {
			track = driven[0].Track
		}
	}
	out.Track = strings.ToLower(track)
	out.CanCopy = !strings.EqualFold(track, s.Track) && s.Ext == ""
	laps, err := l.db.LapsForSetupOn(setupID, track)
	if err != nil {
		return out, err
	}
	versions, err := l.db.Versions(setupID)
	if err != nil {
		return out, err
	}
	seq := map[int64]int{}
	for _, v := range versions {
		seq[v.ID] = v.Seq
	}
	out.Overall = statsOf(laps)
	byVersion := map[int64][]store.Lap{}
	for _, lp := range laps {
		byVersion[lp.VersionID] = append(byVersion[lp.VersionID], lp)
		if lp.Valid && !lp.Pit && lp.HasTemps {
			out.Points = append(out.Points, LapPoint{RoadTemp: lp.Road, AirTemp: lp.Air, LapMs: lp.LapMs, Seq: seq[lp.VersionID]})
		}
	}
	for i := len(versions) - 1; i >= 0; i-- {
		if vl := byVersion[versions[i].ID]; len(vl) > 0 {
			out.Versions = append(out.Versions, VersionLaps{VersionID: versions[i].ID, Seq: versions[i].Seq, LapStats: statsOf(vl)})
		}
	}
	sessions, err := l.db.SessionsForSetup(setupID)
	for _, x := range sessions {
		if strings.EqualFold(x.Track, track) {
			out.Sessions = append(out.Sessions, x)
		}
	}
	return out, err
}

// CopySetupToTrack makes a setup for another track from the version of a setup last driven there,
// and gives it the laps driven there with that version (Q-AC1). Only on the user's button; the new
// setup is put in the game folder when SetupMan manages it (D-73), else it is in the library.
func (l *Library) CopySetupToTrack(setupID int64, track string) (EditResult, error) {
	if l.db == nil {
		return EditResult{}, ErrNoHistory
	}
	s, err := l.db.Setup(setupID)
	if err != nil || s == nil {
		return EditResult{}, history.ErrNotFound
	}
	if s.Ext != "" || strings.EqualFold(s.Track, track) {
		return EditResult{}, errors.New("this setup can't be copied to that track")
	}
	laps, err := l.db.LapsForSetupOn(setupID, track)
	if err != nil {
		return EditResult{}, err
	}
	if len(laps) == 0 {
		return EditResult{}, errors.New("this setup was not driven on that track")
	}
	old, err := l.db.Version(laps[len(laps)-1].VersionID)
	if err != nil || old == nil || old.SetupID != s.ID {
		return EditResult{}, errors.New("the version driven there is no longer stored")
	}
	name := s.Name
	others, err := l.db.SetupsForTrack(s.Game, s.Car, track)
	if err != nil {
		return EditResult{}, err
	}
	taken := func(n string) bool {
		for _, o := range others {
			if strings.EqualFold(o.Name, n) {
				return true
			}
		}
		return false
	}
	for i := 2; taken(name); i++ {
		name = fmt.Sprintf("%s (%d)", s.Name, i)
	}
	m := naming.ParseWith(name, l.Settings().TempRules)
	ns := &store.Setup{Game: s.Game, Car: s.Car, Track: strings.ToLower(track), Name: name, Meta: m,
		Session:         naming.GuessSession(m, l.historyConfig(s.Game).EnduranceMinutes),
		ParentVersionID: old.ID, LinkKind: store.LinkManual, LinkScore: 100}
	_, from := l.readableNames(s.Game, s.Car, s.Track)
	v := &store.Version{Fingerprint: old.Fingerprint, Content: old.Content, Source: "edited", Note: fmt.Sprintf("Copied from %s (%s)", s.Name, from)}
	err = l.db.Tx(func(q store.Q) error {
		if err := q.InsertSetup(ns); err != nil {
			return err
		}
		v.SetupID = ns.ID
		if err := q.InsertVersion(v); err != nil {
			return err
		}
		return q.MoveLapsOnTrack(s.ID, old.ID, track, ns.ID, v.ID)
	})
	if err != nil {
		return EditResult{}, err
	}
	l.recMu.Lock() // a session being recorded there follows
	for id, r := range l.recs {
		if r != nil && id == s.Game && r.setupID == s.ID && r.versionID == old.ID && strings.EqualFold(r.track, track) {
			r.setupID, r.versionID, r.setupName = ns.ID, v.ID, ns.Name
		}
	}
	l.recMu.Unlock()
	l.db.InsertEvent(store.Event{Game: s.Game, Kind: "edited-new", SetupID: ns.ID, VersionID: v.ID,
		Details: map[string]any{"name": name, "from": s.Name, "changes": "copied to another track"}})
	res := EditResult{SetupID: ns.ID, VersionID: v.ID}
	_, to := l.readableNames(s.Game, s.Car, track)
	res.Message = fmt.Sprintf("%s copied to %s with its laps there.", name, to)
	defer l.publish(Event{Type: "history-changed"})
	if l.managed(s.Game) {
		sr, err := l.Stage(ns.ID, 0)
		if err != nil {
			res.Message += " It is in the library; it could not be put in the game folder: " + err.Error()
			return res, nil
		}
		res.InGameFolder, res.Queued, res.GameRunning = true, sr.Queued, sr.GameRunning
	}
	return res, nil
}

// TrackLapTimes sums up all laps on a car and track (fills in the fuel calculator).
func (l *Library) TrackLapTimes(gameID, car, track string) (LapStats, error) {
	if l.db == nil {
		return LapStats{}, nil
	}
	laps, err := l.db.LapsForTrack(gameID, car, track)
	if err != nil {
		return LapStats{}, err
	}
	return statsOf(laps), nil
}

// FormationLap is the fuel a formation lap took on a car and track, from the own recorded races (Q-FU2).
type FormationLap struct {
	Litres float64 `json:"litres"` // average
	Races  int     `json:"races"`  // how many races it comes from
}

// formationFound is what one race's extra log says about its formation lap.
type formationFound struct {
	fuel      float64
	short, ok bool
	size      int64 // of the log when it was read
}

// formationOf reads a race's log once: a formation lap that was found stays the same; a log without one is
// only read again when it has grown (the race is still being recorded).
func (l *Library) formationOf(path string) formationFound {
	st, err := os.Stat(path)
	if err != nil {
		return formationFound{}
	}
	l.formMu.Lock()
	defer l.formMu.Unlock()
	if f, seen := l.formations[path]; seen && (f.ok || f.size == st.Size()) {
		return f
	}
	x, err := telemetry.ReadExtra(path)
	if err != nil {
		return formationFound{}
	}
	f := formationFound{size: st.Size()}
	f.fuel, f.short, f.ok = x.Formation()
	if l.formations == nil {
		l.formations = map[string]formationFound{}
	}
	l.formations[path] = f
	return f
}

// FormationLaps measures full and short formation laps in the last races on a car and track that have
// an extra log; at most three of each. Races = 0: not seen yet.
func (l *Library) FormationLaps(gameID, car, track string) (full, short FormationLap) {
	if l.db == nil || l.TelemetryDir == "" {
		return
	}
	ids, err := l.db.RaceSessions(gameID, car, track, 10)
	if err != nil {
		return
	}
	add := func(f *FormationLap, litres float64) {
		if f.Races < 3 {
			f.Litres = (f.Litres*float64(f.Races) + litres) / float64(f.Races+1)
			f.Races++
		}
	}
	for _, id := range ids {
		if f := l.formationOf(telemetry.ExtraPath(l.TelemetryDir, gameID, id)); f.ok {
			if f.short {
				add(&short, f.fuel)
			} else {
				add(&full, f.fuel)
			}
		}
	}
	return
}

// TrackSetupLapTimes sums up the laps of each setup on a car and track (lap times in Compare, D-141).
func (l *Library) TrackSetupLapTimes(gameID, car, track string) (map[int64]LapStats, error) {
	out := map[int64]LapStats{}
	if l.db == nil {
		return out, nil
	}
	laps, err := l.db.LapsForTrack(gameID, car, track)
	if err != nil {
		return out, err
	}
	by := map[int64][]store.Lap{}
	for _, lp := range laps {
		if lp.SetupID != 0 {
			by[lp.SetupID] = append(by[lp.SetupID], lp)
		}
	}
	for id, ls := range by {
		out[id] = statsOf(ls)
	}
	return out, nil
}

// DefaultSetupLaps is what was driven on a car and track with the game's default setup (D-329).
type DefaultSetupLaps struct {
	Stats    LapStats        `json:"stats"`
	Sessions []store.Session `json:"sessions"`
}

// DefaultSetup sums up the laps driven on a car and track with the game's default setup (D-329): the laps
// without a setup of the sessions SetupMan marked so.
func (l *Library) DefaultSetup(gameID, car, track string) (DefaultSetupLaps, error) {
	out := DefaultSetupLaps{Sessions: []store.Session{}}
	if l.db == nil {
		return out, nil
	}
	ss, err := l.db.DefaultSetupSessions(gameID, car, track)
	if err != nil || len(ss) == 0 {
		return out, err
	}
	out.Sessions = ss
	var laps []store.Lap
	for _, s := range ss {
		ls, err := l.db.LapsForSession(s.ID)
		if err != nil {
			return out, err
		}
		for _, lp := range ls {
			if lp.SetupID == 0 {
				laps = append(laps, lp)
			}
		}
	}
	out.Stats = statsOf(laps)
	return out, nil
}

// UnassignedSessions lists recorded sessions on a car and track whose setup isn't known yet.
func (l *Library) UnassignedSessions(gameID, car, track string) ([]store.Session, error) {
	if l.db == nil {
		return []store.Session{}, nil
	}
	return l.db.UnassignedSessions(gameID, car, track)
}
