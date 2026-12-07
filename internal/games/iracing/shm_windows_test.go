package iracing

import (
	"os"
	"path/filepath"
	"testing"

	"setupman/internal/games/gamekit"
)

// The block read the way SetupMan reads it from iRacing (named shared memory), with the session text.
func TestReadShared(t *testing.T) {
	gamekit.DataDir = filepath.Join(t.TempDir(), "data")
	os.MkdirAll(gamekit.DataDir, 0o755)
	defer func() { gamekit.DataDir = "" }()
	b := fakeBlock(t, map[string]float64{"SessionTime": 100, "IsOnTrack": 1, "LapCompleted": 3, "LapLastLapTime": 88.4567,
		"FuelLevel": 41.5, "LapDistPct": 0.25, "Speed": 50, "PlayerTrackSurface": 3}, sessionSample)
	// iRacing's real block is bigger than this one: SetupMan maps the size there is
	_, done, err := gamekit.FakeShared(memMapName, b)
	if err != nil {
		t.Skip(err)
	}
	defer done()
	g := New()
	g.lv.sessionT = 99
	s := g.read()
	if !s.OK || s.Absent || s.T.Car != "porsche992rgt3" || s.T.CompletedLaps != 3 || s.T.LastLapMs != 88457 {
		t.Fatalf("sample %+v", s)
	}
	if n, _, _ := g.CarInfo("porsche992rgt3"); n == "" {
		t.Fatal("no car name")
	}
}
