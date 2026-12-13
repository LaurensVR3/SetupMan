package backupfolder

// Putting telemetry files back (Q-BK5, D-240): only files that are missing, on the user's button and after a
// confirmation, never while driving. Nothing is ever replaced.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// RestorePlan is what a restore of a game's telemetry would put back.
type RestorePlan struct {
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	To    string `json:"to"`
}

// ErrDriving: not while driving.
var ErrDriving = errors.New("Telemetry can't be restored while driving.")

func (s *Store) restoreList(game string) (GameDir, string, []teleFile, error) {
	for _, g := range s.teleDirs() {
		if g.Game != game {
			continue
		}
		from := s.Usable()
		if from == "" {
			return g, "", nil, errors.New("The backup folder can't be reached.")
		}
		if st, err := os.Stat(g.Dir); g.Own == "" && (g.Dir == "" || err != nil || !st.IsDir()) {
			return g, "", nil, errors.New("The telemetry folder of this game was not found.")
		} else if err != nil || !st.IsDir() {
			g.Dir = "" // only SetupMan's own recordings (D-328): the game's files have nowhere to go back to
		}
		var miss []teleFile
		for _, pt := range g.parts() {
			if pt.dir == "" {
				continue
			}
			src := filepath.Join(from, gameTelemetry, pt.backup)
			have := sizes(pt.dir)
			for _, f := range teleFiles(src) {
				if _, ok := have[strings.ToLower(f.rel)]; !ok {
					f.from, f.to = src, pt.dir
					miss = append(miss, f)
				}
			}
		}
		return g, from, miss, nil
	}
	return GameDir{}, "", nil, errors.New("This game has no telemetry.")
}

// PlanRestore counts the files that are in the backup folder but no longer in the game's telemetry folder.
func (s *Store) PlanRestore(game string) (RestorePlan, error) {
	g, _, miss, err := s.restoreList(game)
	p := RestorePlan{To: g.Dir, Files: len(miss)}
	if p.To == "" {
		p.To = g.Own
	}
	for _, f := range miss {
		p.Bytes += f.size
	}
	return p, err
}

// StartRestore puts the missing files back in the background; Progress tells how far it is.
func (s *Store) StartRestore(game string) error {
	if s.Busy != nil && s.Busy() {
		return ErrDriving
	}
	g, from, miss, err := s.restoreList(game)
	if err != nil {
		return err
	}
	if g.Active {
		return errors.New("A session is being recorded. Restore the telemetry when it has ended.")
	}
	if !s.teleRun.TryLock() {
		return errors.New("Telemetry is being copied. Try again when that is done.")
	}
	s.progress(func(p *Progress) { *p = Progress{Running: true, Restoring: true, Game: game, Total: len(miss)} })
	go func() {
		defer s.teleRun.Unlock()
		n, err := s.restore(g, from, miss)
		log.Printf("backup folder: %d of %d telemetry files of %s put back", n, len(miss), game)
		s.progress(func(p *Progress) {
			*p = Progress{}
			if err != nil {
				p.Error = err.Error()
			}
		})
	}()
	return nil
}

func (s *Store) restore(g GameDir, from string, miss []teleFile) (n int, err error) {
	for _, f := range miss {
		if s.Busy != nil && s.Busy() {
			return n, errors.New("Restoring stopped because you are driving. Start it again afterwards.")
		}
		if free, ok := freeBytes(f.to); ok && free < uint64(f.size)+spare {
			return n, errors.New("There is not enough room on the drive with the telemetry folder.")
		}
		dst := filepath.Join(f.to, f.rel)
		if err := copyNew(filepath.Join(f.from, f.rel), dst); errors.Is(err, os.ErrExist) {
			continue // it came back meanwhile
		} else if err != nil {
			return n, fmt.Errorf("restoring %s: %w", filepath.Base(f.rel), err)
		}
		os.Chtimes(dst, f.mod, f.mod)
		n++
		s.progress(func(p *Progress) { p.Done++ })
	}
	return n, nil
}

// partExt marks a file that is still being put back. Such a file is never taken for a telemetry file.
const partExt = ".setupman-part"

// copyNew copies to a file that doesn't exist yet; it never replaces one. The file only gets its name when it is
// whole and checked: half a file (the PC lost power) would look like the game's, and be backed up as such.
func copyNew(src, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return os.ErrExist
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + partExt
	defer os.Remove(tmp) // gone already when all went well
	if err := copyChecked(src, tmp); err != nil {
		return err
	}
	return moveNew(tmp, dst)
}
