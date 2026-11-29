package motec

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// A written log reads back with its header, channels, samples and exact lap times, and can be cut.
func TestWriteReadBack(t *testing.T) {
	const hz = 50
	// lap clock: an out-lap of 3 s, two laps of 4.01 s and 3.99 s, then 2 s of an in-lap
	var clock, speed []float32
	crossings := []float64{3, 7.01, 11}
	for i := 0; i < 13*hz; i++ {
		t, last := float64(i)/hz, 0.0
		for _, c := range crossings {
			if t >= c {
				last = c
			}
		}
		clock = append(clock, float32(t-last))
		speed = append(speed, float32(i%100))
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "spa-ks_ferrari_488_gt3-2-2026.11.25-21.04.05.ld")
	var buf bytes.Buffer
	err := Write(&buf, WriteInfo{Date: "25/11/2026", Time: "21:04:05", Vehicle: "ks_ferrari_488_gt3", Venue: "Spa", Session: "practice"},
		[]WriteChannel{{Name: "TIME", Unit: "s", Hz: hz, Data: clock}, {Name: "SPEED", Unit: "m/s", Hz: hz, Data: speed}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	lf, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if lf.Date != "25/11/2026" || lf.Time != "21:04:05" || lf.Venue != "Spa" || len(lf.Channels) != 2 {
		t.Fatalf("header: %+v", lf)
	}
	sp, _ := lf.Channel("speed")
	v, err := lf.ReadAll(sp)
	if err != nil || len(v) != len(speed) || v[123] != speed[123] || sp.Unit != "m/s" || sp.Hz != hz {
		t.Fatalf("speed: %v %d %+v", err, len(v), sp)
	}
	laps, err := lf.Laps()
	if err != nil || len(laps) != 4 {
		t.Fatalf("laps: %v %+v", err, laps)
	}
	if !laps[1].Complete || math.Abs(laps[1].Time-4.01) > 0.0005 || math.Abs(laps[2].Time-3.99) > 0.0005 {
		t.Fatalf("lap times: %+v", laps)
	}
	var cut bytes.Buffer
	if _, err := lf.Cut(&cut, 1, 2); err != nil {
		t.Fatalf("cut: %v", err)
	}
}
