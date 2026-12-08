package library

// Keep rules and the disk limit for lap video (spec D-287 Q-VID3, D-290). Every recording stays until
// SetupMan's own lap videos use more than the disk limit. Then the oldest go first: a whole recording
// loses everything except the laps a keep rule protects, which are cut out into small clips first
// (without re-encoding, internal/mp4cut); clips of laps no rule protects any more go too. Starred laps
// and kept races are never removed. Only files SetupMan recorded or cut itself are ever deleted, and
// they are deleted directly: they are in SetupMan's own video folder and too large for the Recycle Bin.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"setupman/internal/mp4cut"
	"setupman/internal/settings"
	"setupman/internal/store"
)

const (
	clipBefore = 3 * time.Second  // a kept lap's clip starts this much before the line (then at the keyframe before)
	clipAfter  = 2 * time.Second  // and ends this much after it
	clipJoin   = 10 * time.Second // kept laps closer together than this share one clip
)

// Keep reasons, shown in Lap analysis.
const (
	keepStarred = "starred"
	keepSession = "session best"
	keepPB      = "best on video"
	keepLast    = "recent"
	keepRace    = "race"
)

// videoKeepSet returns the laps the keep rules protect, with the reason.
func videoKeepSet(laps []store.VideoKeepLap, cfg settings.Video) map[int64]string {
	keep := map[int64]string{}
	type best struct {
		id int64
		ms int
	}
	sessBest := map[int64]best{}
	pb := map[string]best{}
	var order []store.VideoKeepLap // each lap once, oldest first
	seen := map[int64]bool{}
	for _, k := range laps {
		if k.Starred {
			keep[k.LapID] = keepStarred
		}
		if seen[k.LapID] {
			continue
		}
		seen[k.LapID] = true
		order = append(order, k)
		if !k.Valid || k.Pit || k.LapMs <= 0 {
			continue
		}
		if b, ok := sessBest[k.SessionID]; !ok || k.LapMs < b.ms {
			sessBest[k.SessionID] = best{k.LapID, k.LapMs}
		}
		key := k.Game + "|" + strings.ToLower(k.Car) + "|" + strings.ToLower(k.Track)
		if b, ok := pb[key]; !ok || k.LapMs < b.ms {
			pb[key] = best{k.LapID, k.LapMs}
		}
	}
	add := func(id int64, why string) {
		if keep[id] == "" {
			keep[id] = why
		}
	}
	if cfg.KeepPB {
		for _, b := range pb {
			add(b.id, keepPB)
		}
	}
	if cfg.KeepSessionBest {
		for _, b := range sessBest {
			add(b.id, keepSession)
		}
	}
	if cfg.KeepRaces {
		for _, k := range order {
			if k.Kind == "race" {
				add(k.LapID, keepRace)
			}
		}
	}
	for i := len(order) - 1; i >= 0 && i >= len(order)-cfg.KeepLast; i-- {
		add(order[i].LapID, keepLast)
	}
	return keep
}

// videoExts: the only files SetupMan ever deletes from its video folder.
var videoExts = map[string]bool{".mp4": true, ".mov": true, ".mkv": true, ".flv": true, ".ts": true, ".m4v": true}

type tidyResult struct {
	used    int64 // bytes of SetupMan's own lap videos on disk
	freed   int64
	removed int
	clips   int
	warn    string
}

// videoTidy applies the keep rules and the disk limit once.
func (l *Library) videoTidy(cfg settings.Video, stop <-chan struct{}) tidyResult {
	return l.tidyTo(cfg, int64(cfg.LimitGB)<<30, stop)
}

func (l *Library) tidyTo(cfg settings.Video, limit int64, stop <-chan struct{}) tidyResult {
	var r tidyResult
	files, err := l.db.VideoFilesByStatus(store.VideoDone)
	if err != nil {
		r.warn = err.Error()
		return r
	}
	// what is still on disk
	byID := map[int64]*store.VideoFile{}
	var live []*store.VideoFile
	for i := range files {
		f := &files[i]
		fi, err := os.Stat(f.Path)
		if os.IsNotExist(err) {
			l.db.SetVideoStatus(f.ID, store.VideoMissing, 0)
			continue
		}
		if err == nil && fi.Size() != f.Bytes {
			f.Bytes = fi.Size()
			l.db.SetVideoStatus(f.ID, store.VideoDone, f.Bytes)
		}
		byID[f.ID] = f
		live = append(live, f)
		if f.Owned {
			r.used += f.Bytes
		}
	}
	laps, err := l.db.VideoKeepLaps()
	if err != nil {
		r.warn = err.Error()
		return r
	}
	keep := videoKeepSet(laps, cfg)
	inFile := map[int64][]store.VideoKeepLap{}
	inClip := map[int64]bool{} // laps already in a clip on disk
	race := map[int64]bool{}
	for _, k := range laps {
		f := byID[k.FileID]
		if f == nil {
			continue
		}
		inFile[k.FileID] = append(inFile[k.FileID], k)
		if f.Kind == "clip" {
			inClip[k.LapID] = true
		}
		if cfg.KeepRaces && k.Kind == "race" && f.Kind != "clip" {
			race[k.FileID] = true
		}
	}
	if r.used <= limit {
		return r
	}
	// oldest first
	sort.SliceStable(live, func(i, j int) bool { return videoAge(live[i]).Before(videoAge(live[j])) })
	for _, f := range live {
		if r.used <= limit {
			break
		}
		select {
		case <-stop:
			return r
		default:
		}
		if !f.Owned || race[f.ID] || !videoExts[strings.ToLower(filepath.Ext(f.Path))] {
			continue
		}
		var kept []store.VideoKeepLap
		for _, k := range inFile[f.ID] {
			if keep[k.LapID] != "" {
				kept = append(kept, k)
			}
		}
		if f.Kind == "clip" {
			if len(kept) > 0 {
				continue
			}
		} else {
			var need []store.VideoKeepLap
			for _, k := range kept {
				if !inClip[k.LapID] {
					need = append(need, k)
				}
			}
			if len(need) > 0 {
				n, added, err := l.cutVideoClips(f, need)
				if err != nil {
					log.Printf("lap video: keeping laps of %s: %v (the recording stays)", f.Path, err)
					continue
				}
				r.clips += n
				r.used += added
				for _, k := range need {
					inClip[k.LapID] = true
				}
			}
		}
		if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
			log.Printf("lap video: removing %s: %v", f.Path, err)
			continue
		}
		l.db.SetVideoStatus(f.ID, store.VideoDeleted, 0)
		log.Printf("lap video: disk limit: removed %s (%s)", f.Path, sizeText(f.Bytes))
		r.used -= f.Bytes
		r.freed += f.Bytes
		r.removed++
	}
	if r.used > limit {
		r.warn = fmt.Sprintf("The videos you keep use %s, more than the disk limit of %d GB. Raise the limit, keep fewer laps, or unstar some.", sizeText(r.used), cfg.LimitGB)
	}
	return r
}

func videoAge(f *store.VideoFile) time.Time {
	if !f.Zero.IsZero() {
		return f.Zero
	}
	return f.EndedAt
}

// cutVideoClips cuts the given laps out of a recording into clips next to it (laps close together
// share a clip) and places the laps in them. It returns the clips made and their size.
func (l *Library) cutVideoClips(f *store.VideoFile, laps []store.VideoKeepLap) (int, int64, error) {
	sort.Slice(laps, func(i, j int) bool { return laps[i].StartMs < laps[j].StartMs })
	type group struct {
		from, to int64
		laps     []store.VideoKeepLap
	}
	var groups []group
	// the lap as it shows on the picture: with the sync correction (global and this file's), as LapVideos
	shift := int64(l.Settings().Video.DelayMs + f.Delay)
	for _, k := range laps {
		from := k.StartMs + shift - clipBefore.Milliseconds()
		to := k.StartMs + shift + int64(k.LapMs) + clipAfter.Milliseconds()
		if n := len(groups); n > 0 && from <= groups[n-1].to+clipJoin.Milliseconds() {
			g := &groups[n-1]
			g.to = max(g.to, to)
			g.laps = append(g.laps, k)
			continue
		}
		groups = append(groups, group{from, to, []store.VideoKeepLap{k}})
	}
	base := strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
	var made int
	var bytes int64
	for _, g := range groups {
		dst := fmt.Sprintf("%s lap %d.mp4", base, g.laps[0].LapID)
		for i := 2; ; i++ {
			if _, err := os.Stat(dst); os.IsNotExist(err) {
				break
			}
			dst = fmt.Sprintf("%s lap %d (%d).mp4", base, g.laps[0].LapID, i)
		}
		res, err := mp4cut.Cut(f.Path, dst, time.Duration(max(g.from, 0))*time.Millisecond, time.Duration(g.to)*time.Millisecond)
		if err != nil {
			return made, bytes, err
		}
		clip := &store.VideoFile{Game: f.Game, SessionID: f.SessionID, Path: dst, Owned: true, Zero: f.Zero.Add(res.Start),
			EndedAt: time.Now(), Status: store.VideoDone, Kind: "clip", Bytes: res.Bytes, SourceID: f.ID, Delay: f.Delay, Sync: f.Sync, Format: "mp4", OBS: f.OBS}
		if err := l.db.InsertVideoFile(clip); err != nil {
			os.Remove(dst)
			return made, bytes, err
		}
		for _, k := range g.laps {
			v := k.VideoLap
			v.FileID, v.StartMs = clip.ID, k.StartMs-res.Start.Milliseconds()
			if err := l.db.InsertVideoLap(v); err != nil {
				return made, bytes, err
			}
		}
		made++
		bytes += res.Bytes
	}
	return made, bytes, nil
}

func sizeText(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	}
	return fmt.Sprintf("%d KB", b>>10)
}
