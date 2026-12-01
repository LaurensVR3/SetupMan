package folderbackup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// MoveLocal moves the setups folder backups on this PC into the backup folder (Q-BK2, D-236). A copy is read
// back and compared before the original goes.
func (s *Store) MoveLocal() (n int, err error) {
	games, _ := os.ReadDir(s.Dir)
	for _, g := range games {
		if !g.IsDir() || g.Name() != safe(g.Name()) {
			continue
		}
		to := s.gameDir(g.Name())
		if to == s.local(g.Name()) {
			return n, nil // no backup folder, or not reachable
		}
		entries, _ := os.ReadDir(s.local(g.Name()))
		for _, e := range entries {
			if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".zip") {
				continue
			}
			moved, err := moveFile(filepath.Join(s.local(g.Name()), e.Name()), filepath.Join(to, e.Name()))
			if err != nil {
				return n, err
			}
			if moved {
				n++
			}
		}
	}
	return n, nil
}

// moveFile: false when another file with this name is there already (both stay).
func moveFile(src, dst string) (bool, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	if have, err := os.ReadFile(dst); err == nil {
		if !bytes.Equal(have, b) {
			return false, nil
		}
		return true, os.Remove(src)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		os.Remove(tmp)
		return false, err
	}
	if got, err := os.ReadFile(tmp); err != nil || !bytes.Equal(got, b) {
		os.Remove(tmp)
		return false, errors.New("the copy could not be verified")
	}
	if err := os.Rename(tmp, dst); err != nil {
		return false, err
	}
	return true, os.Remove(src)
}
