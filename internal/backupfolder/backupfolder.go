// Package backupfolder keeps copies of SetupMan's data in a folder the user chooses, such as a OneDrive, NAS or
// USB folder (spec D-202, D-224). They are small: a dated ZIP holds the library and the settings (every
// version of every setup is in the library); telemetry logs, which don't change after their session, are copied
// next to the ZIPs once. Restoring puts both together into an ordinary full backup (D-82).
//
// It only writes in <chosen folder>/SetupMan backups/<PC name>, and only deletes its own old ZIPs there.
package backupfolder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"setupman/internal/fullbackup"
	"setupman/internal/testmode"
)

const (
	stateFile = "backup-folder.json" // in SetupMan's data folder
	subFolder = "SetupMan backups"
	// Every is how often a changed library is backed up by itself at most; Check how often that is looked at.
	Every = 6 * time.Hour
	Check = 30 * time.Minute
	keep  = 10 // newest backups kept; of older ones the last of every month, for a year
)

var zipName = regexp.MustCompile(`^backup_(\d{4}-\d{2}-\d{2}_\d{6})\.zip$`)

const zipTime = "2006-01-02_150405"

// ErrNotSet: no backup folder was chosen.
var ErrNotSet = errors.New("No backup folder is set.")

// State is kept in SetupMan's data folder (not in the settings: it belongs to this PC).
type State struct {
	Folder string    `json:"folder"`
	Last   time.Time `json:"last"`            // latest good backup
	Hash   string    `json:"hash,omitempty"`  // of what it held: nothing changed, no new backup
	Error  string    `json:"error,omitempty"` // of the latest attempt
	// Telemetry: the games whose telemetry files are copied too (D-235)
	Telemetry map[string]bool `json:"telemetry,omitempty"`
}

// Backup is one ZIP in the folder.
type Backup struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Bytes     int64     `json:"bytes"`
}

// Store makes the backups.
type Store struct {
	DataDir string
	DB      fullbackup.Snapshotter
	Full    *fullbackup.Store
	// Forbidden are folders that are never written to: the games' setups and telemetry folders.
	Forbidden func() []string
	// Busy: not now (driving).
	Busy func() bool
	// Telemetry lists the games' telemetry folders (telemetry.go).
	Telemetry func() []GameDir
	// Earlier move the backups made on this PC into the folder (Q-BK2).
	Earlier []func() (int, error)

	run sync.Mutex // one backup at a time
	mu  sync.Mutex // the state file

	teleRun sync.Mutex // one copying of telemetry at a time
	progMu  sync.Mutex
	prog    Progress
}

// Load returns the state.
func (s *Store) Load() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) load() State {
	var st State
	if b, err := os.ReadFile(filepath.Join(s.DataDir, stateFile)); err == nil {
		json.Unmarshal(b, &st)
	}
	return st
}

// change reads the state, changes it and writes it, with nothing in between.
func (s *Store) change(f func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.load()
	f(&st)
	return s.write(st)
}

func (s *Store) write(st State) error {
	b, _ := json.MarshalIndent(st, "", "  ")
	p := filepath.Join(s.DataDir, stateFile)
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// SetFolder chooses the folder ("" = none) and checks that it can be used. Backups already there stay.
func (s *Store) SetFolder(folder string) error {
	s.run.Lock()
	defer s.run.Unlock()
	folder = strings.TrimSpace(folder)
	if folder != "" {
		folder = filepath.Clean(folder)
		if err := s.usable(folder); err != nil {
			return err
		}
	}
	return s.change(func(st *State) { *st = State{Folder: folder, Telemetry: st.Telemetry} })
}

// usable: an existing folder that is not inside SetupMan's own data or a game's folder.
func (s *Store) usable(folder string) error {
	if !filepath.IsAbs(folder) {
		return errors.New("Enter the full path of a folder.")
	}
	if !testmode.Allowed(folder) {
		return testmode.ErrOutside
	}
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		return errors.New("The backup folder can't be reached: " + folder)
	}
	bad := []string{s.DataDir}
	if s.Forbidden != nil {
		bad = append(bad, s.Forbidden()...)
	}
	// also when the folder is reached through a link or a mapped drive
	real := resolved(folder)
	for _, b := range bad {
		if b == "" {
			continue
		}
		if inside(folder, b) || inside(real, resolved(b)) {
			return errors.New("Choose a folder outside SetupMan's data and the games' folders.")
		}
	}
	return nil
}

func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func inside(p, dir string) bool {
	p, dir = strings.ToLower(filepath.Clean(p)), strings.ToLower(filepath.Clean(dir))
	return p == dir || strings.HasPrefix(p, strings.TrimRight(dir, `\/`)+string(filepath.Separator))
}

var unsafe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// dir is this PC's own folder, so several PCs can use one backup folder.
func dir(folder string) string {
	pc, _ := os.Hostname()
	if pc = unsafe.ReplaceAllString(pc, "_"); pc == "" {
		pc = "PC"
	}
	return filepath.Join(folder, subFolder, pc)
}

// Dir is where the backups are ("" when no folder is set).
func (s *Store) Dir() string {
	if f := s.Load().Folder; f != "" {
		return dir(f)
	}
	return ""
}

// Usable is this PC's folder in the backup folder, "" when none is set or it can't be used now. Every other
// backup goes there too (D-233).
func (s *Store) Usable() string {
	f := s.Load().Folder
	if f == "" || s.usable(f) != nil {
		return ""
	}
	return dir(f)
}

// Run makes a backup now. changedOnly: only when something changed since the latest one. It reports whether
// one was made.
func (s *Store) Run(changedOnly bool) (bool, error) {
	s.run.Lock()
	defer s.run.Unlock()
	st := s.Load()
	if st.Folder == "" {
		return false, ErrNotSet
	}
	made, hash, err := s.backup(st, changedOnly)
	if err == nil {
		err = s.moveEarlier()
	}
	if err != nil && st.Error != err.Error() {
		log.Printf("backup folder: %v", err) // once, not at every attempt
	}
	if made {
		log.Printf("backup folder: backup made in %s", dir(st.Folder))
	}
	e := s.change(func(now *State) {
		now.Error = ""
		if err != nil {
			now.Error = err.Error()
		}
		if made {
			now.Last, now.Hash = time.Now(), hash
		}
	})
	if err == nil {
		err = e
	}
	return made, err
}

// moveEarlier moves the backups on this PC into the folder: made before it was chosen or while it was away.
func (s *Store) moveEarlier() error {
	for _, move := range s.Earlier {
		n, err := move()
		if n > 0 {
			log.Printf("backup folder: %d earlier backups moved into it", n)
		}
		if err != nil {
			return fmt.Errorf("moving earlier backups: %w", err)
		}
	}
	return nil
}

func (s *Store) backup(st State, changedOnly bool) (made bool, hash string, err error) {
	if err := s.usable(st.Folder); err != nil {
		return false, "", err
	}
	tmp := filepath.Join(s.DataDir, ".backup-folder.db")
	os.Remove(tmp)
	defer os.Remove(tmp)
	if err := s.DB.BackupTo(tmp); err != nil {
		return false, "", fmt.Errorf("copying the library: %w", err)
	}
	set := fullbackup.WithoutSecrets(filepath.Join(s.DataDir, "settings.json"))
	logs := s.logs()
	h := sha256.New()
	if err := hashDB(h, tmp); err != nil {
		return false, "", err
	}
	h.Write(set)
	for _, l := range logs {
		fmt.Fprintf(h, "%s %d\n", l.name, l.size)
	}
	hash = hex.EncodeToString(h.Sum(nil))
	if changedOnly && hash == st.Hash {
		return false, hash, nil
	}
	d := dir(st.Folder)
	// a copy of each log first: a ZIP only appears when everything it belongs with is there
	for _, l := range logs {
		dst := filepath.Join(d, filepath.FromSlash(l.name))
		if have, err := os.Stat(dst); err == nil && have.Size() == l.size {
			continue
		}
		if err := copyFile(l.path, dst); err != nil {
			return false, "", fmt.Errorf("copying %s: %w", filepath.Base(l.path), err)
		}
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return false, "", err
	}
	now := time.Now()
	id := "backup_" + now.Format(zipTime)
	names := make([]string, len(logs))
	for i, l := range logs {
		names[i] = l.name
	}
	if err := fullbackup.WriteLight(filepath.Join(d, id+".zip"), now, tmp, set, names); err != nil {
		return false, "", err
	}
	prune(d, now)
	return true, hash, nil
}

// hashDB hashes a library copy without the parts of its header that count changes (bytes 24-27, 92-99):
// the same content gives the same hash.
func hashDB(w io.Writer, p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 100)
	if _, err := io.ReadFull(f, head); err != nil {
		return err
	}
	clear(head[24:28])
	clear(head[92:100])
	w.Write(head)
	_, err = io.Copy(w, f)
	return err
}

type logFile struct {
	name, path string
	size       int64
}

// logs are the files a full backup holds besides the library: extra logs, data pack telemetry, kept laps.
func (s *Store) logs() []logFile {
	var out []logFile
	for name, p := range fullbackup.TelemetryFiles(s.DataDir) {
		if st, err := os.Stat(p); err == nil {
			out = append(out, logFile{name, p, st.Size()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// copyFile copies through a temporary file and reads the copy back.
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := copyChecked(src, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// copyChecked copies a file, makes sure it is on the disk, and reads the copy back. Telemetry files can be hundreds
// of MB, so they are never held in memory.
func copyChecked(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	want := sha256.New()
	_, err = io.Copy(out, io.TeeReader(in, want))
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	back, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer back.Close()
	got := sha256.New()
	if _, err := io.Copy(got, back); err != nil || !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
		return errors.New("the copy could not be verified")
	}
	return nil
}

// prune deletes old ZIPs: the newest ones stay, and of older ones the last of every month for a year.
func prune(d string, now time.Time) {
	for _, id := range surplus(list(d), now) {
		os.Remove(filepath.Join(d, id+".zip"))
	}
}

func surplus(all []Backup, now time.Time) []string {
	var out []string
	months := map[string]bool{}
	for i, b := range all { // newest first
		m := b.CreatedAt.Format("2006-01")
		monthly := !months[m] && b.CreatedAt.After(now.AddDate(-1, 0, 0))
		months[m] = true
		if i >= keep && !monthly {
			out = append(out, b.ID)
		}
	}
	return out
}

func list(d string) []Backup {
	entries, _ := os.ReadDir(d)
	out := []Backup{}
	for _, e := range entries {
		m := zipName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		t, err := time.ParseInLocation(zipTime, m[1], time.Local)
		if err != nil {
			continue
		}
		b := Backup{ID: strings.TrimSuffix(e.Name(), ".zip"), CreatedAt: t}
		if st, err := e.Info(); err == nil {
			b.Bytes = st.Size()
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// List returns the backups of this PC in the folder, newest first.
func (s *Store) List() []Backup {
	if d := s.Dir(); d != "" {
		return list(d)
	}
	return []Backup{}
}

// Prepare turns a backup of the folder into an ordinary full backup, which can then be restored as usual.
// missing counts telemetry logs that are no longer in the folder.
func (s *Store) Prepare(id string) (sum fullbackup.Summary, missing int, err error) {
	d := s.Dir()
	if d == "" || !zipName.MatchString(id+".zip") {
		return sum, 0, fullbackup.ErrNotFound
	}
	s.run.Lock()
	defer s.run.Unlock()
	own := filepath.Join(s.DataDir, "settings.json")
	return s.Full.AddLight(filepath.Join(d, id+".zip"), d, func(set []byte) []byte { return fullbackup.WithSecrets(set, own) })
}

// Loop backs up by itself until stop is closed: a few minutes after the start and then at most every Every,
// when something changed and nobody is driving.
func (s *Store) Loop(stop <-chan struct{}) {
	t := time.NewTimer(3 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		st := s.Load()
		if st.Folder != "" && time.Since(st.Last) >= Every && !(s.Busy != nil && s.Busy()) {
			s.Run(true)
		}
		s.CopyTelemetry()
		t.Reset(Check)
	}
}
