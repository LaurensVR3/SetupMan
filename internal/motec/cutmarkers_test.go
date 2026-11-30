package motec

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// A log without a lap clock (AC EVO) is cut by the crossings in its .ldx file.
func TestCutWithoutClock(t *testing.T) {
	dir := t.TempDir()
	save := func(name string, b []byte, crossings []float64) *File {
		var x bytes.Buffer
		WriteLDX(&x, crossings)
		os.WriteFile(filepath.Join(dir, name+".ldx"), x.Bytes(), 0o644)
		p := filepath.Join(dir, name+".ld")
		os.WriteFile(p, b, 0o644)
		f, err := Open(p)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		if _, err := f.Laps(); err != nil {
			t.Fatal(err)
		}
		return f
	}
	data := func(hz int) []float32 {
		v := make([]float32, 300*hz)
		for i := range v {
			v[i] = float32(i)
		}
		return v
	}
	var b bytes.Buffer
	if err := Write(&b, WriteInfo{Date: "30/11/2026", Time: "12:00:00", Vehicle: "car", Venue: "track"},
		[]WriteChannel{{"SPEED", "spd", "km/h", 20, data(20)}, {"GEAR", "gear", "", 5, data(5)}}); err != nil {
		t.Fatal(err)
	}
	src := save("src", b.Bytes(), []float64{33.317, 123.456, 212.987, 298.5})
	var out bytes.Buffer
	res, err := src.Cut(&out, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if res.Offset != 122 {
		t.Errorf("starts at %v", res.Offset)
	}
	cut := save("cut", out.Bytes(), res.Crossings)
	laps := cut.MarkerLaps()
	if len(laps) < 3 || !laps[1].Complete || !laps[2].Complete ||
		math.Abs(laps[1].Time-89.531) > 1e-5 || math.Abs(laps[2].Time-85.513) > 1e-5 {
		t.Fatalf("%+v", laps)
	}
	for _, name := range []string{"SPEED", "GEAR"} {
		c, _ := cut.Channel(name)
		v, err := cut.Read(c, 0, 2)
		if err != nil || v[0] != float32(122*c.Hz) || v[1] != float32(122*c.Hz+1) {
			t.Errorf("%s: %v %v", name, v, err)
		}
	}
	if _, err := src.Cut(&out, 0, 1); err == nil {
		t.Error("the part before the first crossing was cut as a lap")
	}
}
