package backupfolder

// Telemetry files in the backup folder (Q-BK3, D-235): per game a switch, the same for files the game writes
// (MoTeC) and for SetupMan's own recordings. They are only read; each is copied once, next to the ZIPs in
// game-telemetry/<game>, never while driving. Copies are never deleted: not when the switch goes off and not
// when the session is deleted in SetupMan.

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	gameTelemetry = "game-telemetry"
	// fresh files may still be written
	fresh = time.Minute
	// room that stays free on the drive with the backup folder
	spare = 2 << 30
)

// GameDir is a game's telemetry folder. Active: a session is being recorded now (its file may be replaced).
type GameDir struct {
	Game   string
	Dir    string
	Active bool
}

// GameTelemetry is a game's telemetry for the page: what there is, and how much of it is in the backup folder.
type GameTelemetry struct {
	Game  string `json:"game"`
	On    bool   `json:"on"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	Saved int    `json:"saved"`
	// extra logs and kept laps: always in the backup
	Extra int `json:"extra"`
}

// Progress of copying telemetry.
type Progress struct {
	Running bool   `json:"running"`
	Game    string `json:"game"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Error   string `json:"error,omitempty"`
	// Restoring: files are put back, not copied to the backup folder
	Restoring bool `json:"restoring,omitempty"`
}

type teleFile struct {
	rel  string
	size int64
	mod  time.Time
}

// teleFiles are the MoTeC files below a folder.
func teleFiles(dir string) (out []teleFile) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if ext := strings.ToLower(filepath.Ext(p)); ext != ".ld" && ext != ".ldx" {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		st, e := d.Info()
		if err == nil && e == nil {
			out = append(out, teleFile{rel, st.Size(), st.ModTime()})
		}
		return nil
	})
	return out
}

func sizes(dir string) map[string]int64 {
	m := map[string]int64{}
	for _, f := range teleFiles(dir) {
		m[strings.ToLower(f.rel)] = f.size
	}
	return m
}

func (s *Store) teleDirs() []GameDir {
	if s.Telemetry == nil {
		return nil
	}
	return s.Telemetry()
}

// Games lists every game's telemetry.
func (s *Store) Games() []GameTelemetry {
	st := s.Load()
	to := s.Usable()
	logs := s.logs()
	out := []GameTelemetry{}
	for _, g := range s.teleDirs() {
		t := GameTelemetry{Game: g.Game, On: st.Telemetry[g.Game]}
		have := map[string]int64{}
		if to != "" {
			have = sizes(filepath.Join(to, gameTelemetry, g.Game))
		}
		for _, f := range teleFiles(g.Dir) {
			t.Files++
			t.Bytes += f.size
			if n, ok := have[strings.ToLower(f.rel)]; ok && n >= f.size {
				t.Saved++
			}
		}
		for _, l := range logs {
			name := strings.TrimPrefix(l.name, "telemetry/")
			if strings.HasPrefix(name, g.Game+"-") || strings.HasPrefix(name, "kept/"+g.Game+"/") && strings.HasSuffix(name, ".ld") {
				t.Extra++
			}
		}
		out = append(out, t)
	}
	return out
}

// SetTelemetry switches a game's telemetry on or off.
func (s *Store) SetTelemetry(game string, on bool) error {
	known := false
	for _, g := range s.teleDirs() {
		known = known || g.Game == game
	}
	if !known {
		return errors.New("This game has no telemetry.")
	}
	return s.change(func(st *State) {
		m := map[string]bool{}
		for k, v := range st.Telemetry {
			m[k] = v
		}
		m[game] = on
		st.Telemetry = m
	})
}

// Progress tells how far copying is.
func (s *Store) Progress() Progress {
	s.progMu.Lock()
	defer s.progMu.Unlock()
	return s.prog
}

func (s *Store) progress(f func(*Progress)) {
	s.progMu.Lock()
	f(&s.prog)
	s.progMu.Unlock()
}

// CopyTelemetry copies what is not in the backup folder yet, until somebody drives. Every file is checked after
// copying. A second call while one is busy does nothing.
func (s *Store) CopyTelemetry() {
	if !s.teleRun.TryLock() {
		return
	}
	defer s.teleRun.Unlock()
	s.progress(func(p *Progress) { *p = Progress{Running: true, Error: p.Error} })
	n, err := s.copyTelemetry()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.progress(func(p *Progress) {
		if msg != "" && msg != p.Error {
			log.Printf("backup folder: telemetry: %s", msg)
		}
		*p = Progress{Error: msg}
	})
	if n > 0 {
		log.Printf("backup folder: %d telemetry files copied", n)
	}
}

func (s *Store) copyTelemetry() (n int, err error) {
	for _, g := range s.teleDirs() {
		st := s.Load()
		if st.Folder == "" || !st.Telemetry[g.Game] || g.Dir == "" || g.Active {
			continue
		}
		if err := s.usable(st.Folder); err != nil {
			return n, err
		}
		to := filepath.Join(dir(st.Folder), gameTelemetry, g.Game)
		have := sizes(to)
		var todo []teleFile
		for _, f := range teleFiles(g.Dir) {
			// a file that got smaller is damaged, not newer: the whole copy stays
			if old, ok := have[strings.ToLower(f.rel)]; (!ok || old < f.size) && time.Since(f.mod) > fresh {
				todo = append(todo, f)
			}
		}
		s.progress(func(p *Progress) { p.Game, p.Done, p.Total = g.Game, 0, len(todo) })
		for _, f := range todo {
			if s.Busy != nil && s.Busy() {
				return n, nil // goes on at the next check
			}
			if now := s.Load(); now.Folder != st.Folder || !now.Telemetry[g.Game] {
				break // switched off or moved meanwhile
			}
			if err := s.usable(st.Folder); err != nil { // the drive can go away in between
				return n, err
			}
			if free, ok := freeBytes(st.Folder); ok && free < uint64(f.size)+spare {
				return n, fmt.Errorf("There is not enough room in the backup folder: %.1f GB is free, and 2 GB is kept free.", float64(free)/(1<<30))
			}
			src, dst := filepath.Join(g.Dir, f.rel), filepath.Join(to, f.rel)
			if err := copyFile(src, dst); errors.Is(err, os.ErrNotExist) {
				continue // deleted meanwhile
			} else if err != nil {
				return n, fmt.Errorf("copying %s: %w", filepath.Base(f.rel), err)
			}
			os.Chtimes(dst, f.mod, f.mod)
			n++
			s.progress(func(p *Progress) { p.Done++ })
		}
	}
	return n, nil
}
