package recycle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAccepts(t *testing.T) {
	for _, c := range []struct {
		b  bin
		n  int64
		ok bool
	}{
		{bin{max: 1000}, 1000, true}, {bin{max: 1000}, 1001, false}, {bin{max: 1000, used: 600}, 500, false},
		{bin{max: 1000, off: true}, 1, false}, {bin{}, 1, false},
	} {
		if err := c.b.accepts(c.n); (err == nil) != c.ok {
			t.Errorf("%+v with %d bytes: %v", c.b, c.n, err)
		}
	}
}

// Nothing is deleted when something about the request is wrong. (That files really arrive in the bin
// is only tested when asked for: it leaves a file in the user's Recycle Bin.)
func TestMoveRefuses(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.ld")
	os.WriteFile(f, []byte("x"), 0o644)
	for _, bad := range [][]string{{f, filepath.Join(dir, "missing.ld")}, {f, dir}, {f, "a.ld"}, {f, filepath.Join(dir, "*.ld")}, {f, `\\server\share\b.ld`}} {
		if Move(bad) == nil {
			t.Errorf("%v was accepted", bad)
		}
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%v: the good file was deleted", bad)
		}
	}
	if err := Move(nil); err != nil {
		t.Error(err)
	}
}

func TestMoveForReal(t *testing.T) {
	if os.Getenv("SETUPMAN_RECYCLE_TEST") == "" {
		t.Skip("leaves a file in the Recycle Bin")
	}
	dir := t.TempDir()
	root := filepath.VolumeName(dir) + `\`
	a, b := filepath.Join(dir, "setupman test 1.ld"), filepath.Join(dir, "setupman test 2.ldx")
	os.WriteFile(a, []byte("one"), 0o644)
	os.WriteFile(b, []byte("two"), 0o644)
	before, err := look(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := Move([]string{a, b}); err != nil {
		t.Fatal(err)
	}
	after, _ := look(root)
	if after.items != before.items+2 {
		t.Errorf("the bin had %d items, now %d", before.items, after.items)
	}
}
