package r3e

import (
	"testing"
	"time"

	"setupman/internal/games/gamekit"
)

// The block read the way SetupMan reads it from RaceRoom (named shared memory), not only parsed.
func TestReadShared(t *testing.T) {
	_, done, err := gamekit.FakeShared(mapName, fakeBlock())
	if err != nil {
		t.Skip(err)
	}
	defer done()
	g := New()
	g.cat.cat, g.cat.check = testCatalog(t), time.Now()
	g.lv.simTime = 99
	s := g.read()
	if !s.OK || s.Absent || s.T.Car != "audi_r8_lms_gt3_evo" || s.T.CompletedLaps != 4 || g.LiveHint() != "" {
		t.Fatalf("sample %+v, hint %q", s, g.LiveHint())
	}
}
