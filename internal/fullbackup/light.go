package fullbackup

// Light backups in the user's backup folder (D-224): library and settings in a ZIP, the telemetry logs beside it.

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
	"time"
)

// ReasonFolder is the reason of a full backup made from one in the backup folder.
const ReasonFolder = "From the backup folder"

// TelemetryFiles lists SetupMan's own telemetry files a backup holds: name in the backup → path. Extra logs
// (D-162), telemetry from data packs (D-201) and kept laps (D-216); the game's own files never (D-160).
func TelemetryFiles(dataDir string) map[string]string {
	files := map[string]string{}
	for _, pattern := range []string{"*.smx.gz", "packs/*/*.ld*", "kept/*/*.ld*"} {
		found, _ := filepath.Glob(filepath.Join(dataDir, TelemetryDir, filepath.FromSlash(pattern)))
		for _, p := range found {
			if rel, err := filepath.Rel(dataDir, p); err == nil {
				files[filepath.ToSlash(rel)] = p
			}
		}
	}
	return files
}

// WriteLight writes a light backup; logs are the names of the files kept beside it.
func WriteLight(dst string, at time.Time, libraryPath string, settings []byte, logs []string) error {
	m := Manifest{Kind: "setupman-full-backup", Version: 1, CreatedAt: at, Reason: ReasonFolder, Files: map[string]string{}, Beside: logs}
	files := map[string]string{libraryFile: libraryPath}
	if settings != nil {
		p := libraryPath + ".settings"
		if err := os.WriteFile(p, settings, 0o644); err != nil {
			return err
		}
		defer os.Remove(p)
		files[settingsFile] = p
	}
	tmp := dst + ".tmp"
	err := writeZip(tmp, files, &m)
	if err == nil {
		_, err = verify(tmp)
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// besideName: a telemetry file name that stays inside the telemetry folder.
func besideName(name string) bool {
	parts := strings.Split(name, "/")
	switch {
	case len(parts) == 2 && parts[0] == TelemetryDir:
		base, ok := strings.CutSuffix(parts[1], ".smx.gz")
		return ok && validID(base)
	case len(parts) == 4 && parts[0] == TelemetryDir && (parts[1] == "packs" || parts[1] == "kept"):
		return validID(parts[2]) && validLogName(parts[3])
	}
	return false
}

// AddLight makes an ordinary full backup of a light one and the logs beside it. settings may change the
// settings on the way. missing counts the logs that are not there (any more).
func (s *Store) AddLight(zipPath, besideDir string, settings func([]byte) []byte) (sum Summary, missing int, err error) {
	if _, err := os.Stat(zipPath); err != nil {
		return sum, 0, ErrNotFound
	}
	old, err := verify(zipPath)
	if err != nil {
		return sum, 0, err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return sum, 0, err
	}
	defer zr.Close()
	if err := os.MkdirAll(s.local(), 0o755); err != nil {
		return sum, 0, err
	}
	id := "folder_" + old.CreatedAt.Format("2006-01-02_150405") + "_" + time.Now().Format("150405")
	if fileExists(s.Path(id)) {
		return sum, 0, errors.New("this backup was prepared a moment ago; try again")
	}
	tmp := filepath.Join(s.local(), id+".zip.tmp")
	defer os.Remove(tmp) // renamed when all went well
	f, err := os.Create(tmp)
	if err != nil {
		return sum, 0, err
	}
	defer f.Close()
	m := Manifest{Kind: old.Kind, Version: 1, CreatedAt: old.CreatedAt, Reason: ReasonFolder, Files: map[string]string{}}
	zw := zip.NewWriter(f)
	put := func(name string, data []byte) error {
		h := sha256.Sum256(data)
		m.Files[name] = hex.EncodeToString(h[:])
		w, err := zw.Create(name)
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}
	for _, zf := range zr.File {
		if zf.Name != libraryFile && zf.Name != settingsFile {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return sum, 0, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return sum, 0, err
		}
		if zf.Name == settingsFile && settings != nil {
			data = settings(data)
		}
		if err := put(zf.Name, data); err != nil {
			return sum, 0, err
		}
	}
	for _, name := range old.Beside {
		if !besideName(name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(besideDir, filepath.FromSlash(name)))
		if errors.Is(err, os.ErrNotExist) {
			missing++
			continue
		}
		if err != nil {
			return sum, missing, err
		}
		if err := put(name, data); err != nil {
			return sum, missing, err
		}
	}
	if err := writeManifest(zw, &m); err != nil {
		return sum, missing, err
	}
	if err := f.Close(); err != nil {
		return sum, missing, err
	}
	if _, err := verify(tmp); err != nil {
		return sum, missing, err
	}
	if err := os.Rename(tmp, filepath.Join(s.local(), id+".zip")); err != nil {
		return sum, missing, err
	}
	sum, err = s.summary(id)
	return sum, missing, err
}

// WithoutSecrets returns the settings without the network PIN, the sign-in token, the MapTiler key and the
// OBS password: the backup folder can be in a cloud. Network access is off in the copy (it would have no PIN).
func WithoutSecrets(p string) []byte {
	var m map[string]any
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &m) != nil {
		return nil
	}
	delete(m, "network")
	delete(m, "mapTilerKey")
	dropOBSPassword(m)
	b, _ = json.MarshalIndent(m, "", "  ")
	return b
}

// dropOBSPassword removes the OBS WebSocket password (video telemetry, D-287) from settings.
func dropOBSPassword(m map[string]any) {
	if v, ok := m["video"].(map[string]any); ok {
		delete(v, "password")
	}
}

// WithSecrets puts this PC's own network settings, key and OBS password back.
func WithSecrets(set []byte, p string) []byte {
	var m, own map[string]any
	if json.Unmarshal(set, &m) != nil {
		return set
	}
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &own) == nil {
		for _, k := range []string{"network", "mapTilerKey"} {
			if v, ok := own[k]; ok {
				m[k] = v
			}
		}
		ov, _ := own["video"].(map[string]any)
		if pw, ok := ov["password"]; ok {
			if v, ok := m["video"].(map[string]any); ok {
				v["password"] = pw
			}
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return b
}
