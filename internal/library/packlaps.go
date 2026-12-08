package library

import (
	"sort"
	"strings"

	"setupman/internal/store"
)

// PackLap is one of the user's own laps with telemetry, for the lap table of Create data pack (D-304).
type PackLap struct {
	store.TeleLapRow
	CarName   string `json:"carName"`
	TrackName string `json:"trackName"`
	SetupName string `json:"setupName,omitempty"`
	Video     bool   `json:"video"` // the lap has a video
}

// PackLaps lists every full lap with telemetry of one game on every track, newest first: the user's own
// only (laps from data packs are never sent on).
func (l *Library) PackLaps(gameID string) ([]PackLap, error) {
	out := []PackLap{}
	if l.db == nil || l.game(gameID) == nil {
		return out, nil
	}
	rows, err := l.db.TelemetryTrackLaps(gameID, "", "")
	if err != nil {
		return nil, err
	}
	type names struct{ car, track string }
	named := map[string]names{}
	setups := map[int64]string{}
	var lapIDs []int64
	for _, r := range rows {
		if r.Ext != "" {
			continue
		}
		key := strings.ToLower(r.Car) + "\x00" + strings.ToLower(r.Track)
		n, ok := named[key]
		if !ok {
			n.car, _, _, n.track = l.teleNames(gameID, r.Car, r.Track)
			named[key] = n
		}
		p := PackLap{TeleLapRow: r, CarName: n.car, TrackName: n.track}
		if id := r.SetupID; id != 0 {
			if _, ok := setups[id]; !ok {
				if s, _ := l.db.Setup(id); s != nil {
					setups[id] = s.Name
				}
			}
			p.SetupName = setups[id]
		}
		if r.LapID != 0 {
			lapIDs = append(lapIDs, r.LapID)
		}
		out = append(out, p)
	}
	// which laps have a video, in parts (SQLite takes a limited number of values per query)
	video := map[int64]bool{}
	for i := 0; i < len(lapIDs); i += 500 {
		part := lapIDs[i:min(i+500, len(lapIDs))]
		vs, err := l.db.VideosOfLaps(part)
		if err != nil {
			return nil, err
		}
		for id := range vs {
			video[id] = true
		}
	}
	for i := range out {
		out[i].Video = out[i].LapID != 0 && video[out[i].LapID]
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.StartedAt.Equal(b.StartedAt) {
			return a.StartedAt.After(b.StartedAt)
		}
		if a.SessionFile != b.SessionFile {
			return a.SessionFile > b.SessionFile
		}
		return a.Lap > b.Lap
	})
	return out, nil
}
