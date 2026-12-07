package fullbackup

// Moving earlier backups into the backup folder (Q-BK2, D-236).

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MoveLocal moves the full backups on this PC into the backup folder. The folder can be in a cloud, so the PIN,
// sign-in token and MapTiler key are left out on the way. The copy is checked before the original goes.
func (s *Store) MoveLocal() (n int, err error) {
	to := s.dir()
	if to == s.local() {
		return 0, nil
	}
	entries, _ := os.ReadDir(s.local())
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".zip")
		if !ok || !e.Type().IsRegular() || !validID(id) || strings.HasPrefix(id, "folder_") { // folder_: made from the backup folder itself
			continue
		}
		src, dst := filepath.Join(s.local(), e.Name()), filepath.Join(to, e.Name())
		if _, err := verify(src); err != nil {
			continue // damaged: stays where it is
		}
		if !fileExists(dst) {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return n, err
			}
			if err := withoutSecretsCopy(src, dst); err != nil {
				return n, err
			}
		}
		same, err := sameBackup(src, dst)
		if err != nil {
			return n, err
		}
		if !same {
			continue // another backup with this name: both stay
		}
		if err := os.Remove(src); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// sameBackup: both are whole and hold the same, the settings aside.
func sameBackup(a, b string) (bool, error) {
	ma, err := verify(a)
	if err != nil {
		return false, err
	}
	mb, err := verify(b)
	if err != nil {
		return false, err
	}
	if len(ma.Files) != len(mb.Files) || !ma.CreatedAt.Equal(mb.CreatedAt) {
		return false, nil
	}
	for name, h := range ma.Files {
		if got, ok := mb.Files[name]; !ok || name != settingsFile && got != h {
			return false, nil
		}
	}
	return true, nil
}

// withoutSecretsCopy copies a full backup through a temporary file, with the secrets taken out of its settings.
func withoutSecretsCopy(src, dst string) (err error) {
	m, err := verify(src)
	if err != nil {
		return err
	}
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		if err != nil {
			os.Remove(tmp)
		}
	}()
	zw := zip.NewWriter(f)
	for _, zf := range zr.File {
		if zf.Name == manifestName {
			continue
		}
		if zf.Name != settingsFile {
			if err := zw.Copy(zf); err != nil { // as it is, without packing it again
				return err
			}
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if data = dropSecrets(data); data == nil {
			return errors.New("the settings in the backup can't be read")
		}
		h := sha256.Sum256(data)
		m.Files[settingsFile] = hex.EncodeToString(h[:])
		w, err := zw.Create(settingsFile)
		if err == nil {
			_, err = w.Write(data)
		}
		if err != nil {
			return err
		}
	}
	m.NoSecrets = true
	if err := writeManifest(zw, m); err != nil { // closes the ZIP
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := verify(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func dropSecrets(b []byte) []byte {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	delete(m, "network")
	delete(m, "mapTilerKey")
	dropOBSPassword(m)
	b, _ = json.MarshalIndent(m, "", "  ")
	return b
}
