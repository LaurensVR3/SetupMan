package library

// Deleting the telemetry files of a session (issue #5, Q-DEL1; changes D-160 on the owner's decision):
// whole files only, after confirmation, only to the Recycle Bin. Laps the user wants to keep are first
// cut into small files in SetupMan's own folder (telemetry\kept\<game>); when that fails nothing is
// deleted. The game's files are never edited. The recorded laps and their times stay.

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"setupman/internal/game"
	"setupman/internal/history"
	"setupman/internal/motec"
	"setupman/internal/recycle"
	"setupman/internal/store"
	"setupman/internal/telemetry"
	"setupman/internal/testmode"
)

// keptPrefix starts the names of files with kept laps (in KeptDir, not in the game's folder).
const keptPrefix = "kept/"

// recycleFiles moves files to the Recycle Bin (replaced in tests).
var recycleFiles = recycle.Move

// KeptDir is where a game's kept laps are.
func (l *Library) KeptDir(gameID string) string {
	if l.TelemetryDir == "" {
		return ""
	}
	return filepath.Join(l.TelemetryDir, "kept", gameID)
}

// telePath is where an indexed file is on disk ("" = unknown).
func (l *Library) telePath(f *store.TeleFile) string {
	switch {
	case f.Pack != "": // from a data pack: in SetupMan's own folder (D-201)
		return filepath.Join(l.PacksDir(), filepath.FromSlash(f.Name))
	case strings.HasPrefix(f.Name, keptPrefix):
		if dir := l.KeptDir(f.Game); dir != "" {
			return filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(f.Name, keptPrefix)))
		}
		return ""
	case strings.HasPrefix(f.Name, recPrefix): // SetupMan's own recording next to the game's files (D-328)
		if dir := l.recordFolder(f.Game); dir != "" {
			return filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(f.Name, recPrefix)))
		}
		return ""
	}
	g := l.game(f.Game)
	if g == nil {
		return ""
	}
	if folder := l.teleFolder(g); folder != "" {
		return filepath.Join(folder, filepath.FromSlash(f.Name))
	}
	return ""
}

// DeletePlan is what deleting a session's telemetry would do.
type DeletePlan struct {
	Files   []DeleteFile `json:"files"`
	Bytes   int64        `json:"bytes"`
	CanKeep bool         `json:"canKeep"` // single laps can be kept
	Laps    []KeepLap    `json:"laps"`    // the laps that can be kept
	// Sessions: the recorded sessions whose laps are in these files (a file can hold a whole race weekend)
	Sessions []string `json:"sessions"`
}

// DeleteFile is one file that goes to the Recycle Bin.
type DeleteFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// KeepLap is a lap that can be kept.
type KeepLap struct {
	FileID    int64  `json:"fileId"`
	N         int    `json:"n"`
	Lap       int    `json:"lap"`
	LapMs     int    `json:"lapMs"`
	Valid     bool   `json:"valid"`
	Reference bool   `json:"reference"`
	Note      string `json:"note"`
	Kind      string `json:"kind"`
}

// deletable returns the file a session is shown as and all its saves, with their laps.
func (l *Library) deletable(id int64) (*store.TeleFile, []store.TeleFile, []store.TeleLap, error) {
	if l.db == nil {
		return nil, nil, nil, ErrNoHistory
	}
	f, err := l.db.TelemetryFile(id)
	if err != nil {
		return nil, nil, nil, err
	}
	if f == nil || f.KeptBy != 0 {
		return nil, nil, nil, history.ErrNotFound
	}
	if f.Pack != "" || f.Ext != "" {
		return nil, nil, nil, errors.New("this session came with a data pack; remove the pack in Settings → Data packs")
	}
	files, err := l.db.TelemetrySaves(id)
	if err != nil {
		return nil, nil, nil, err
	}
	laps, err := l.db.TelemetrySessionLaps(id)
	return f, files, laps, err
}

// TelemetryDeletePlan says what deleting a session's telemetry would do.
func (l *Library) TelemetryDeletePlan(id int64) (DeletePlan, error) {
	p := DeletePlan{Files: []DeleteFile{}, Laps: []KeepLap{}, Sessions: []string{}}
	f, files, laps, err := l.deletable(id)
	if err != nil {
		return p, err
	}
	p.CanKeep = l.KeptDir(f.Game) != ""
	for _, x := range files {
		p.Files = append(p.Files, DeleteFile{x.Name, x.Size})
		p.Bytes += x.Size
	}
	kinds := map[int64]string{}
	for _, lp := range laps {
		if lp.SessionID != 0 {
			if _, ok := kinds[lp.SessionID]; !ok {
				kinds[lp.SessionID] = ""
				if s, _ := l.db.Session(lp.SessionID); s != nil {
					kinds[lp.SessionID] = s.Kind
					p.Sessions = append(p.Sessions, s.Kind)
				}
			}
		}
		if lp.Complete && lp.DistM >= 100 {
			p.Laps = append(p.Laps, KeepLap{FileID: lp.FileID, N: lp.N, Lap: lp.Lap, LapMs: lp.LapMs, Valid: lp.Valid == nil || *lp.Valid,
				Reference: lp.Reference, Note: lp.Note, Kind: kinds[lp.SessionID]})
		}
	}
	return p, nil
}

// DeleteTelemetry moves the files of a session to the Recycle Bin, after cutting out the laps to keep.
// names are the files the user confirmed: when they are not exactly the session's files now (the game
// saved again), nothing happens.
func (l *Library) DeleteTelemetry(id int64, names []string, keep []TeleRef) (kept int, err error) {
	f, files, laps, err := l.deletable(id)
	if err != nil {
		return 0, err
	}
	if l.Live() == game.LiveDriving {
		return 0, errors.New("telemetry can't be deleted while driving")
	}
	t := l.tele()
	t.syncMu.Lock() // no indexing meanwhile
	locked := true
	unlock := func() {
		if locked {
			locked = false
			t.syncMu.Unlock()
		}
	}
	defer unlock()

	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var paths []string
	for _, x := range files {
		if !want[x.Name] {
			return 0, errors.New("the files of this session have changed since; open the session again")
		}
		delete(want, x.Name)
		p := l.telePath(&x)
		root := l.teleFolder(l.game(f.Game))
		if strings.HasPrefix(x.Name, keptPrefix) {
			root = l.KeptDir(f.Game)
		} else if strings.HasPrefix(x.Name, recPrefix) {
			root = l.recordFolder(f.Game)
		}
		st, err := os.Lstat(p)
		if p == "" || root == "" || !isInside(root, p) || !testmode.Allowed(root) || err != nil || !st.Mode().IsRegular() ||
			!strings.EqualFold(filepath.Ext(p), ".ld") || telemetry.Changed(store.TeleKnown{Size: x.Size, Modified: x.Modified}, st.Size(), st.ModTime()) {
			return 0, fmt.Errorf("%s has changed or is gone; nothing was deleted. Check for new files and try again", x.Name)
		}
		paths = append(paths, p)
		if ldx := strings.TrimSuffix(p, filepath.Ext(p)) + ".ldx"; fileIs(ldx) {
			paths = append(paths, ldx)
		}
	}
	if len(want) > 0 || len(paths) == 0 {
		return 0, errors.New("the files of this session have changed since; open the session again")
	}

	made, refs, err := l.keepLaps(f, files, laps, keep)
	undo := func() {
		for _, m := range made {
			os.Remove(m.path)
			os.Remove(strings.TrimSuffix(m.path, ".ld") + ".ldx")
			if m.id != 0 {
				l.db.DeleteTelemetryFile(m.id)
			}
		}
	}
	if err != nil {
		undo()
		return 0, fmt.Errorf("the laps to keep could not be saved, so nothing was deleted: %w", err)
	}
	if err := recycleFiles(paths); err != nil {
		gone := 0
		for _, p := range paths {
			if !fileIs(p) {
				gone++
			}
		}
		if gone == 0 {
			undo()
			return 0, err
		}
		log.Printf("telemetry %s: only %d of %d files went to the Recycle Bin: %v", f.Game, gone, len(paths), err)
		err = fmt.Errorf("only %d of %d files went to the Recycle Bin: %w", gone, len(paths), err)
		unlock()
		l.teleSync(f.Game)
		return len(keep), err
	}
	for _, x := range files {
		l.db.SetTelemetryMissing(x.ID, true)
	}
	for _, r := range refs {
		if err := l.db.SetLapReference(r.id, r.n); err != nil {
			log.Printf("telemetry: keeping the reference lap: %v", err)
		}
	}
	t.mu.Lock()
	if s := t.states[f.Game]; s != nil {
		s.refresh = true // the saves and full laps are worked out again
	}
	t.mu.Unlock()
	log.Printf("telemetry %s: %d files of a session (%s, %s) moved to the Recycle Bin, %d laps kept", f.Game, len(paths), f.Car, f.Track, len(keep))
	unlock()
	l.teleSync(f.Game) // marks them as gone and links the kept laps
	return len(keep), nil
}

func fileIs(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular()
}

type keptFile struct {
	path string
	id   int64
}

// keptRef is a kept lap that was the reference lap.
type keptRef struct {
	id int64
	n  int
}

// keepLaps cuts the laps to keep into files of their own, one per run of consecutive laps, indexes them
// and reads them back: every lap must be there with the same time.
func (l *Library) keepLaps(f *store.TeleFile, files []store.TeleFile, laps []store.TeleLap, keep []TeleRef) (made []keptFile, refs []keptRef, err error) {
	if len(keep) == 0 {
		return nil, nil, nil
	}
	dir := l.KeptDir(f.Game)
	if dir == "" {
		return nil, nil, errors.New("there is no place to keep them")
	}
	byRef := map[TeleRef]store.TeleLap{}
	for _, lp := range laps {
		if lp.Complete {
			byRef[TeleRef{FileID: lp.FileID, N: lp.N}] = lp
		}
	}
	perFile := map[int64][]store.TeleLap{}
	for _, k := range keep {
		lp, ok := byRef[k]
		if !ok {
			return nil, nil, errors.New("one of the laps is not a full lap of this session")
		}
		perFile[k.FileID] = append(perFile[k.FileID], lp)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	for _, src := range files {
		list := perFile[src.ID]
		sort.Slice(list, func(i, j int) bool { return list[i].N < list[j].N })
		for len(list) > 0 {
			n := 1
			for n < len(list) && list[n].N == list[n-1].N+1 {
				n++
			}
			k, err := l.keepRun(dir, src, list[:n])
			if k.path != "" {
				made = append(made, k)
			}
			if err != nil {
				return made, nil, err
			}
			for i, lp := range list[:n] { // a kept lap that was the reference lap stays it
				if lp.Reference {
					refs = append(refs, keptRef{k.id, i + 1})
				}
			}
			list = list[n:]
		}
	}
	return made, refs, nil
}

func (l *Library) keepRun(dir string, src store.TeleFile, run []store.TeleLap) (k keptFile, err error) {
	lf, err := motec.Open(l.telePath(&src))
	if err != nil {
		return k, err
	}
	defer lf.Close()
	var buf bytes.Buffer
	res, err := lf.Cut(&buf, run[0].N, run[len(run)-1].N)
	if err != nil {
		return k, err
	}
	start := src.StartedAt.Add(time.Duration(res.Offset * float64(time.Second)))
	saved := start.Add(time.Duration(res.Duration * float64(time.Second))).Truncate(time.Second)
	base := ""
	for try := 0; ; try++ {
		base = recordName(src.Track, src.Car, len(run), saved)
		_, err := os.Lstat(filepath.Join(dir, base))
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return k, err // the folder can't be read, the name is too long, …: nothing is deleted
		}
		if try > 1000 {
			return k, errors.New("no free file name was found")
		}
		saved = saved.Add(time.Second)
	}
	p := filepath.Join(dir, base)
	k.path = p
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		return k, err
	}
	var ldx bytes.Buffer
	motec.WriteLDX(&ldx, res.Crossings)
	if err := os.WriteFile(strings.TrimSuffix(p, ".ld")+".ldx", ldx.Bytes(), 0o644); err != nil {
		return k, err
	}
	nf, nl, err := telemetry.IndexFileAs(dir, base, src.Game, telemetry.ParseName, logsWithoutClock(l.game(src.Game)))
	if err != nil {
		return k, err
	}
	for i, lp := range run { // the first lap of the cut log is lap 1
		if i+1 >= len(nl) || !nl[i+1].Complete || nl[i+1].LapMs != lp.LapMs {
			return k, fmt.Errorf("lap %d could not be read back", lp.Lap)
		}
	}
	nf.Name = keptPrefix + base
	if err := l.db.SaveTelemetryFile(nf, nl); err != nil {
		return k, err
	}
	k.id = nf.ID
	ids, sid := map[int]int64{}, int64(0)
	for i, lp := range run {
		if lp.LapID != 0 {
			ids[i+1], sid = lp.LapID, lp.SessionID
		}
		l.db.SetPackLapNumber(nf.ID, i+1, lp.Lap) // "lap 7", as in its session
		if lp.Note != "" {
			if err := l.db.SetTelemetryLapNote(nf.ID, i+1, lp.Note); err != nil {
				return k, err
			}
		}
	}
	if sid == 0 {
		sid = src.SessionID
	}
	if sid != 0 {
		if err := l.db.LinkTelemetry(nf.ID, sid, ids); err != nil {
			return k, err
		}
	} else if src.SetupID != 0 {
		if err := l.db.SetTelemetrySetup(nf.ID, src.SetupID, src.VersionID); err != nil {
			return k, err
		}
	}
	return k, nil
}
