package fullbackup

import (
	"os"
	"path/filepath"
	"testing"

	"setupman/internal/store"
)

func TestCreateRestore(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "library.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	s := &store.Setup{Game: "acc", Car: "c", Track: "t", Name: "before"}
	if err := db.InsertSetup(s); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"theme":"dark"}`), 0o644)
	folderZip := filepath.Join(t.TempDir(), "x.zip")
	os.WriteFile(folderZip, []byte("folder backup bytes"), 0o644)

	fb := &Store{DataDir: dataDir}
	sum, err := fb.Create(ReasonManual, db, map[FolderRef]string{{Game: "acc", ID: "2026-11-18_140000"}: folderZip})
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Games) != 1 || sum.Reason != ReasonManual {
		t.Errorf("summary: %+v", sum)
	}

	// Change things after the backup.
	s.Name = "after"
	db.UpdateSetup(s)
	os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"theme":"light"}`), 0o644)

	if err := fb.ScheduleRestore(sum.ID); err != nil {
		t.Fatal(err)
	}
	if !fb.Pending() {
		t.Fatal("restore not pending")
	}
	db.Close() // SetupMan restarts: the library is closed before the restore

	folderDir := filepath.Join(dataDir, "backups")
	safetyRan := false
	applied, err := fb.ApplyPending(func() error {
		sdb, err := store.Open(dbPath)
		if err != nil {
			return err
		}
		defer sdb.Close()
		_, err = fb.Create(ReasonBeforeRestore, sdb, nil)
		safetyRan = err == nil
		return err
	}, folderDir)
	if err != nil || !applied {
		t.Fatalf("apply: %v %v", applied, err)
	}
	if !safetyRan || fb.Pending() {
		t.Error("no safety backup, or still pending")
	}
	db2, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if got, _ := db2.Setup(s.ID); got == nil || got.Name != "before" {
		t.Errorf("library not restored: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dataDir, "settings.json")); string(b) != `{"theme":"dark"}` {
		t.Errorf("settings not restored: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(folderDir, "acc", "2026-11-18_140000.zip")); string(b) != "folder backup bytes" {
		t.Error("folder backup not added to the ACC setups folder backups")
	}
	list, _ := fb.List()
	if len(list) != 2 || list[0].Reason != ReasonBeforeRestore {
		t.Errorf("list: %+v", list)
	}

	// A damaged or foreign file is refused.
	if _, err := fb.AddFile([]byte("not a zip")); err == nil {
		t.Error("accepted a non-zip")
	}
	good, _ := os.ReadFile(fb.Path(sum.ID))
	if added, err := fb.AddFile(good); err != nil || added.ID == sum.ID {
		t.Errorf("add file: %+v %v", added, err)
	}
	if fb.Path("../evil") != "" {
		t.Error("path traversal id accepted")
	}
}

// Kept laps have no other copy: they must come back whatever their car and track are called (review 2026-11-30:
// names over 64 characters were left out of the restore without a word).
func TestKeptLapsComeBack(t *testing.T) {
	dataDir := t.TempDir()
	db, err := store.Open(filepath.Join(dataDir, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"nurburgring_24h-lamborghini_huracan_gt3_evo2-1-2026.11.17-22.06.38.ld", "nurburgring_24h-lamborghini_huracan_gt3_evo2-1-2026.11.17-22.06.38.ldx",
		"rt track (v2)-my~car [mod]-3-2026.11.17-22.06.38.ld"}
	kept := filepath.Join(dataDir, TelemetryDir, "kept", "acc")
	os.MkdirAll(kept, 0o755)
	for _, n := range names {
		os.WriteFile(filepath.Join(kept, n), []byte(n), 0o644)
	}
	fb := &Store{DataDir: dataDir}
	sum, err := fb.Create(ReasonManual, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fb.ScheduleRestore(sum.ID); err != nil {
		t.Fatal(err)
	}
	db.Close()
	os.RemoveAll(kept)
	if ok, err := fb.ApplyPending(func() error { return nil }, filepath.Join(dataDir, "backups")); err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, n := range names {
		if b, err := os.ReadFile(filepath.Join(kept, n)); err != nil || string(b) != n {
			t.Errorf("%s did not come back: %v", n, err)
		}
	}
	for _, bad := range []string{"", ".ld", "a.txt", "..ld", "a\\b.ld", "a/b.ld", "c:x.ld", "a\x00.ld", ".hidden.ld"} {
		if validLogName(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// Damaged settings must not become empty settings on the PC a backup is restored on.
func TestDamagedSettingsInBackup(t *testing.T) {
	data, out := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(data, settingsFile), []byte(`{"theme":`), 0o644)
	s := &Store{DataDir: data, Folder: func() string { return out }}
	sum, err := s.Create(ReasonManual, textDB("library"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ScheduleRestore(sum.ID); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(data, settingsFile), []byte(`{"theme":"dark"}`), 0o644)
	if _, err := s.ApplyPending(func() error { return nil }, filepath.Join(data, "backups")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(data, settingsFile)); string(b) != `{"theme":"dark"}` {
		t.Errorf("%q", b)
	}
}

type textDB string

func (d textDB) BackupTo(p string) error { return os.WriteFile(p, []byte(d), 0o644) }
