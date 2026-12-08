package library

import (
	"testing"
	"time"

	"setupman/internal/store"
)

// The lap table of Create data pack (D-304): every full lap with telemetry on every track, newest first,
// with names, the setup and whether the lap has a video; laps from data packs are left out.
func TestPackLaps(t *testing.T) {
	l, id := senderWithLaps(t)
	laps, err := l.PackLaps("acc")
	if err != nil {
		t.Fatal(err)
	}
	if len(laps) != 3 {
		t.Fatalf("laps %+v", laps)
	}
	for i, lp := range laps {
		if lp.TrackName == "" || lp.CarName == "" || lp.SetupID != id || lp.SetupName == "" || lp.Video {
			t.Fatalf("lap %d: %+v", i, lp)
		}
	}
	if laps[0].Lap < laps[2].Lap {
		t.Errorf("not newest first: lap %d before lap %d", laps[0].Lap, laps[2].Lap)
	}
	// a video for the last lap
	vf := &store.VideoFile{Game: "acc", Path: "x.mp4", Owned: true, Zero: time.Now(), Status: store.VideoDone, Format: "hybrid_mp4"}
	if err := l.db.InsertVideoFile(vf); err != nil {
		t.Fatal(err)
	}
	l.db.InsertVideoLap(store.VideoLap{LapID: laps[0].LapID, FileID: vf.ID, StartMs: 1000, LapMs: laps[0].LapMs})
	if laps, _ = l.PackLaps("acc"); !laps[0].Video || laps[1].Video {
		t.Fatalf("video flags %v %v", laps[0].Video, laps[1].Video)
	}
	if none, err := l.PackLaps("nope"); err != nil || len(none) != 0 {
		t.Fatalf("unknown game: %v %v", none, err)
	}
}
