package ams2

import (
	"os"
	"path/filepath"
	"testing"

	"setupman/internal/games/gamekit"
)

// The block read the way SetupMan reads it from AMS2 (named shared memory, sequence number), not only parsed.
func TestReadShared(t *testing.T) {
	gamekit.DataDir = filepath.Join(t.TempDir(), "data")
	os.MkdirAll(gamekit.DataDir, 0o755)
	defer func() { gamekit.DataDir = "" }()
	b := fakeBlock()
	write, done, err := gamekit.FakeShared(mapName, b)
	if err != nil {
		t.Skip(err)
	}
	defer done()
	g := New()
	s := g.read()
	if !s.OK || s.Absent || s.T.Car != "ginetta_g55_gt3" || s.T.CompletedLaps != 5 {
		t.Fatalf("sample %+v", s)
	}
	if n, _, _ := g.CarInfo("ginetta_g55_gt3"); n != "Ginetta G55 GT3" {
		t.Fatalf("car name not learned: %q", n)
	}
	// AMS2 in the middle of writing (odd sequence number): no sample rather than a torn one
	b[oSequence] = 7
	write(b)
	if s := g.read(); s.OK {
		t.Fatalf("torn block used %+v", s)
	}
}
