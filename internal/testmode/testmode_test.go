package testmode

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestTestFolder(t *testing.T) {
	defer func() { root = "" }()
	used := t.TempDir()
	os.WriteFile(filepath.Join(used, "setup.json"), []byte("{}"), 0o644)
	if Enable(used) == nil || On() {
		t.Fatal("a folder with files was accepted")
	}
	if e, _ := os.ReadDir(used); len(e) != 1 {
		t.Fatal("something was written in a refused folder")
	}
	if !Allowed(used) {
		t.Fatal("normal use: every folder is allowed")
	}

	dir := filepath.Join(t.TempDir(), "test")
	if err := Enable(dir); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(Dir("Documents"), 0o755)
	if err := Enable(dir); err != nil { // a second run uses the same folder
		t.Fatal(err)
	}
	if !Allowed(Dir("Documents")) || !Allowed("") {
		t.Error("a folder inside was refused")
	}
	sibling := dir + "-other"
	os.MkdirAll(sibling, 0o755)
	for _, p := range []string{dir, used, sibling, filepath.Join(dir, "..", "test-other"), filepath.Dir(dir), Dir("missing")} {
		if Allowed(p) {
			t.Errorf("%s was allowed", p)
		}
	}
	if runtime.GOOS == "windows" { // a junction inside the folder that leads out of it
		link := Dir("link")
		if err := exec.Command("cmd", "/c", "mklink", "/J", link, used).Run(); err != nil {
			t.Skip("no junction could be made")
		}
		if Allowed(link) {
			t.Error("a junction to a folder outside was allowed")
		}
	}
}
