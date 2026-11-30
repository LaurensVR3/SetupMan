package backupfolder

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"setupman/internal/folderbackup"
	"strings"
	"testing"
	"time"

	"setupman/internal/fullbackup"
	"setupman/internal/store"
)

func newStore(t *testing.T) (*Store, *store.Store, string) {
	t.Helper()
	data, folder := t.TempDir(), t.TempDir()
	db, err := store.Open(filepath.Join(data, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	os.WriteFile(filepath.Join(data, "settings.json"), []byte(`{"theme":"dark","mapTilerKey":"KEY-1","network":{"allow":true,"pin":"123456","token":"TOK"}}`), 0o644)
	os.MkdirAll(filepath.Join(data, "telemetry", "kept", "acc"), 0o755)
	os.WriteFile(filepath.Join(data, "telemetry", "acc-1.smx.gz"), []byte("log one"), 0o644)
	os.WriteFile(filepath.Join(data, "telemetry", "kept", "acc", "spa-my car-1-x.ld"), []byte("kept lap"), 0o644)
	s := &Store{DataDir: data, DB: db, Full: &fullbackup.Store{DataDir: data}}
	if err := s.SetFolder(folder); err != nil {
		t.Fatal(err)
	}
	return s, db, folder
}

func TestBackupAndRestore(t *testing.T) {
	s, db, _ := newStore(t)
	db.InsertSetup(&store.Setup{Game: "acc", Car: "c", Track: "t", Name: "before"})
	if made, err := s.Run(true); !made || err != nil {
		t.Fatal(made, err)
	}
	if made, err := s.Run(true); made || err != nil {
		t.Fatalf("a backup without a change: %v %v", made, err)
	}
	// nothing secret in the folder
	filepath.Walk(s.Dir(), func(p string, st os.FileInfo, _ error) error {
		if strings.HasSuffix(p, ".tmp") {
			t.Error("left behind:", p)
		}
		return nil
	})
	set := string(fullbackup.WithoutSecrets(filepath.Join(s.DataDir, "settings.json")))
	for _, secret := range []string{"123456", "TOK", "KEY-1"} {
		if strings.Contains(set, secret) {
			t.Error("in the backup:", secret)
		}
	}
	id := s.List()[0].ID
	// a disaster: the telemetry is gone and the library changed
	db.InsertSetup(&store.Setup{Game: "acc", Car: "c", Track: "t", Name: "after"})
	os.RemoveAll(filepath.Join(s.DataDir, "telemetry"))
	sum, missing, err := s.Prepare(id)
	if err != nil || missing != 0 {
		t.Fatal(missing, err)
	}
	if err := s.Full.ScheduleRestore(sum.ID); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if ok, err := s.Full.ApplyPending(func() error { return nil }, filepath.Join(s.DataDir, "backups")); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for name, want := range map[string]string{"telemetry/acc-1.smx.gz": "log one", "telemetry/kept/acc/spa-my car-1-x.ld": "kept lap"} {
		if b, _ := os.ReadFile(filepath.Join(s.DataDir, filepath.FromSlash(name))); string(b) != want {
			t.Errorf("%s: %q", name, b)
		}
	}
	b, _ := os.ReadFile(filepath.Join(s.DataDir, "settings.json"))
	if !strings.Contains(string(b), "123456") || !strings.Contains(string(b), "KEY-1") || !strings.Contains(string(b), "dark") {
		t.Errorf("settings after the restore: %s", b)
	}
	re, err := store.Open(filepath.Join(s.DataDir, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer re.Close()
	all, _ := re.SetupsForGame("acc")
	if len(all) != 1 || all[0].Name != "before" {
		t.Errorf("%d setups", len(all))
	}
}

func TestChangedLogIsCopiedAgain(t *testing.T) {
	s, _, _ := newStore(t)
	s.Run(false)
	p := filepath.Join(s.DataDir, "telemetry", "acc-1.smx.gz")
	os.WriteFile(p, []byte("log one, longer"), 0o644)
	if made, err := s.Run(true); err != nil || !made {
		// two backups within a second share a name: the second replaces the first, which holds the same
		t.Fatal(made, err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Dir(), "telemetry", "acc-1.smx.gz")); string(b) != "log one, longer" {
		t.Errorf("%q", b)
	}
}

func TestFolderRefused(t *testing.T) {
	s, _, folder := newStore(t)
	setups := t.TempDir()
	s.Forbidden = func() []string { return []string{setups, ""} }
	sub := filepath.Join(setups, "car")
	os.Mkdir(sub, 0o755)
	for _, bad := range []string{setups, sub, strings.ToUpper(sub), s.DataDir, filepath.Join(s.DataDir, "telemetry"), filepath.Join(folder, "missing"), "relative"} {
		if err := s.SetFolder(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if s.Load().Folder != filepath.Clean(folder) {
		t.Error("a refused folder replaced the good one")
	}
	// a setups folder that lies elsewhere later (e.g. changed in Settings) is checked again at every backup
	s.Forbidden = func() []string { return []string{folder} }
	if made, err := s.Run(false); made || err == nil || s.Load().Error == "" {
		t.Error("written into a game folder")
	}
}

func TestDriveGone(t *testing.T) {
	s, _, folder := newStore(t)
	os.RemoveAll(folder)
	if made, err := s.Run(true); made || err == nil {
		t.Fatal(made, err)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the missing folder was made")
	}
	os.Mkdir(folder, 0o755)
	if made, err := s.Run(true); !made || err != nil || s.Load().Error != "" {
		t.Error(made, err)
	}
}

func TestSurplusAndForeignFiles(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	var all []Backup
	for i := 0; i < 900; i++ {
		at := now.AddDate(0, 0, -i)
		all = append(all, Backup{ID: at.Format("d20060102"), CreatedAt: at})
	}
	gone := surplus(all, now)
	if left := len(all) - len(gone); left < 20 || left > 24 { // 10 newest, one a month for about a year
		t.Errorf("%d kept", left)
	}
	d := t.TempDir()
	for i := 0; i < 14; i++ {
		os.WriteFile(filepath.Join(d, "backup_"+now.AddDate(0, 0, -i).Format(zipTime)+".zip"), nil, 0o644)
	}
	for _, n := range []string{"holiday.zip", "backup_2020.zip", "backup_2026-11-01_120000.zip.bak", "notes.txt"} {
		os.WriteFile(filepath.Join(d, n), nil, 0o644)
	}
	prune(d, now)
	for _, n := range []string{"holiday.zip", "backup_2020.zip", "backup_2026-11-01_120000.zip.bak", "notes.txt"} {
		if _, err := os.Stat(filepath.Join(d, n)); err != nil {
			t.Error("deleted:", n)
		}
	}
	if n := len(list(d)); n != 10 {
		t.Errorf("%d left", n)
	}
}

// Full and setups folder backups go to the backup folder (D-233): nothing secret in it, this PC's own PIN stays
// at a restore, and on this PC when the folder can't be reached.
func TestEveryBackupInFolder(t *testing.T) {
	s, db, folder := newStore(t)
	s.Full.Folder = s.Usable
	old, err := (&fullbackup.Store{DataDir: s.DataDir}).Create("old", db, nil)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := s.Full.Create("new", db, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := s.Full.Path(sum.ID)
	if !strings.HasPrefix(p, folder) {
		t.Fatal("not in the backup folder: ", p)
	}
	list, err := s.Full.List()
	if err != nil || len(list) != 2 || s.Full.Path(old.ID) == "" {
		t.Fatal("both must be listed: ", list, err)
	}
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "settings.json" && (strings.Contains(string(b), "123456") || strings.Contains(string(b), "KEY-1")) {
			t.Error("secrets in the backup folder")
		}
	}
	zr.Close()
	own := filepath.Join(s.DataDir, "settings.json")
	os.WriteFile(own, []byte(`{"theme":"light","mapTilerKey":"KEY-2","network":{"pin":"999999"}}`), 0o644)
	if err := s.Full.ScheduleRestore(sum.ID); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if ok, err := s.Full.ApplyPending(func() error { return nil }, filepath.Join(s.DataDir, "backups")); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, _ := os.ReadFile(own); !strings.Contains(string(b), "dark") || !strings.Contains(string(b), "999999") || !strings.Contains(string(b), "KEY-2") {
		t.Errorf("settings after the restore: %s", b)
	}
}

func TestFolderBackupsFollow(t *testing.T) {
	s, _, folder := newStore(t)
	game := t.TempDir()
	os.WriteFile(filepath.Join(game, "a.json"), []byte("{}"), 0o644)
	fb := &folderbackup.Store{Dir: filepath.Join(s.DataDir, "backups"), Folder: s.Usable}
	b, err := fb.Create("acc", game, "x")
	if err != nil || !strings.HasPrefix(fb.Path("acc", b.ID), folder) {
		t.Fatal(b, err)
	}
	os.RemoveAll(folder)
	b, err = fb.Create("acc", game, "y")
	if err != nil || !strings.HasPrefix(fb.Path("acc", b.ID), s.DataDir) {
		t.Fatal("no backup on this PC while the folder is away: ", b, err)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("a missing folder was made")
	}
}
