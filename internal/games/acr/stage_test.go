package acr

import (
	"encoding/binary"
	"fmt"
	"math"
	"testing"
	"time"
	"unicode/utf16"
)

// sim plays AC Rally's pages.
type sim struct {
	ph, gr, st []byte
	now        time.Time
	packet     int
	ms         float64
	dist       float64
}

func newSim() *sim {
	s := &sim{ph: make([]byte, physicsSize), gr: make([]byte, graphicsSize), st: make([]byte, staticSize), now: time.Unix(1_800_000_000, 0), packet: 10}
	text(s.st, sCar, "HyundaiI20NRally2")
	text(s.st, sTrack, "Munster")
	return s
}

func text(b []byte, o int, s string) {
	for i := 0; i < 15 && o+2*i+2 <= len(b); i++ {
		binary.LittleEndian.PutUint16(b[o+2*i:], 0)
	}
	for i, c := range utf16.Encode([]rune(s)) {
		binary.LittleEndian.PutUint16(b[o+2*i:], c)
	}
}
func putF(b []byte, o int, v float64) {
	binary.LittleEndian.PutUint32(b[o:], math.Float32bits(float32(v)))
}
func putI(b []byte, o, v int) { binary.LittleEndian.PutUint32(b[o:], uint32(int32(v))) }

// show writes the pages; simulated: the car is being driven (else a pause or a replay).
func (s *sim) show(simulated bool) {
	if simulated {
		s.packet++
		putI(s.ph, 20, 4000)
		putF(s.ph, 72, 3000)
	}
	putI(s.ph, 0, s.packet)
	m := int(math.Round(s.ms))
	text(s.gr, gClock, fmt.Sprintf("%02d:%02d.%03d", m/60000, m/1000%60, m%1000))
	putF(s.gr, gDistance, s.dist)
}

// drive runs for d: the clock runs, or not (on the line, after the finish).
func (s *sim) drive(st *stage, d, step time.Duration, speed float64, clockRuns, simulated bool) (v view) {
	for t := time.Duration(0); t < d; t += step {
		s.now = s.now.Add(step)
		if clockRuns {
			s.ms += float64(step.Milliseconds())
		}
		s.dist += speed * step.Seconds()
		s.show(simulated)
		v = st.update(s.ph, s.gr, s.now)
	}
	return v
}

// A stage is found at any reading rhythm: the recorder's 20 ms and SetupMan's own check every 2 s.
func TestStage(t *testing.T) {
	for _, step := range []time.Duration{20 * time.Millisecond, 2 * time.Second} {
		s, st := newSim(), &stage{}
		v := s.drive(st, 10*time.Second, step, 0, false, true)
		if !v.live || v.phase != ready || v.done != 0 {
			t.Fatalf("%v on the line: %+v", step, v)
		}
		v = s.drive(st, 60*time.Second, step, 30, true, true)
		if v.phase != running || v.ms != 60000 {
			t.Fatalf("%v running: %+v", step, v)
		}
		v = s.drive(st, 20*time.Second, step, 0, false, false) // a pause: clock and distance stand still
		if v.live || v.phase != running || v.done != 0 {
			t.Fatalf("%v paused: %+v", step, v)
		}
		s.drive(st, 40*time.Second, step, 30, true, true)
		crossed := s.now                                      // the clock stops on the line
		v = s.drive(st, 8*time.Second, step, 25, false, true) // over the line, rolling on
		if v.phase != finished || v.done != 1 || v.lastMs != 100000 {
			t.Fatalf("%v finished: %+v", step, v)
		}
		// the finish is the last reading that saw the clock move, not the one that saw it stand still (D-305)
		if !v.finishAt.Equal(crossed) {
			t.Errorf("%v: finish at %v, want %v", step, v.finishAt.Sub(crossed), time.Duration(0))
		}
		run := v.run
		s.drive(st, 10*time.Second, step, 0, false, true)
		s.ms, s.dist = 0, 0
		v = s.drive(st, 4*time.Second, step, 0, false, true)
		if v.phase != ready || v.run < run {
			t.Fatalf("%v back on the line: %+v", step, v)
		}
		s.drive(st, 30*time.Second, step, 30, true, true)
		s.ms, s.dist = 0, 0 // restarted halfway
		if v = s.drive(st, 4*time.Second, step, 0, false, true); v.done != 1 || v.phase != ready {
			t.Fatalf("%v restarted: %+v", step, v)
		}
	}
}

// A replay runs the clock on a blank physics page; SetupMan started during a stage waits for the next one; a car
// standing still on track does not finish the stage.
func TestNoStage(t *testing.T) {
	s, st := newSim(), &stage{}
	s.drive(st, 2*time.Second, 20*time.Millisecond, 0, false, true)
	if v := s.drive(st, 30*time.Second, 20*time.Millisecond, 30, true, false); v.phase == running || v.done != 0 {
		t.Errorf("replay: %+v", v)
	}
	s, st = newSim(), &stage{}
	s.ms = 45000
	s.drive(st, 30*time.Second, 20*time.Millisecond, 30, true, true)
	if v := s.drive(st, 5*time.Second, 20*time.Millisecond, 30, false, true); v.done != 0 {
		t.Errorf("joined halfway: %+v", v)
	}
	s, st = newSim(), &stage{}
	s.drive(st, 2*time.Second, 20*time.Millisecond, 0, false, true)
	s.drive(st, 20*time.Second, 20*time.Millisecond, 30, true, true)
	if v := s.drive(st, 20*time.Second, 20*time.Millisecond, 0, true, true); v.phase != running || v.done != 0 {
		t.Errorf("standing still: %+v", v)
	}
	if v := (&stage{}).update(nil, nil, time.Now()); v.live {
		t.Error("no pages")
	}
}

func TestClockText(t *testing.T) {
	for in, want := range map[string]int{"00:00.000": 0, "03:25.417": 205417, "1:03:25.417": 3805417, "0:07.5": 7500} {
		if v, ok := clock(in); !ok || v != want {
			t.Errorf("%q: %d %v", in, v, ok)
		}
	}
	for _, in := range []string{"", "-:--.---", "12", "1:75.000", "a:b"} {
		if _, ok := clock(in); ok {
			t.Errorf("%q was read", in)
		}
	}
}

func TestValuesAndSample(t *testing.T) {
	s := newSim()
	putF(s.ph, 28, 108)
	putF(s.ph, 348, 573.15)
	putF(s.ph, 288, 283.15)
	putF(s.ph, 292, 293.15)
	for i := 0; i < 4; i++ {
		putF(s.ph, 88+4*i, 29)
	}
	putI(s.ph, 16, 3)
	putF(s.gr, gPos+8, -12.5)
	dst := make([]float32, len(recordFields))
	values(recordFields, s.ph, s.gr, dst)
	at := map[string]float32{}
	for i, f := range recordFields {
		at[f.name] = dst[i]
	}
	if at["SPEED"] != 30 || math.Abs(float64(at["BRAKE_TEMP_LF"])-300) > 0.01 || at["GEAR"] != 2 || at["TYRE_PRESS_RR"] != 29 {
		t.Errorf("%v", at)
	}
	ex := make([]float32, len(extraFields))
	values(extraFields, s.ph, s.gr, ex)
	if ex[len(ex)-1] != -12.5 {
		t.Errorf("position %v", ex[len(ex)-3:])
	}
	g := New()
	s.show(true)
	g.sample(s.ph, s.gr, s.st, s.now)
	s.show(true)
	got := g.sample(s.ph, s.gr, s.st, s.now.Add(time.Second))
	if !got.OK || got.Status != 2 || !got.T.Live || !got.T.Stage || plain(got.T.Car) != "hyundaii20nrally2" || plain(got.T.Track) != "munster" ||
		math.Abs(got.T.AirTemp-10) > 0.01 || !got.T.PressuresKnown {
		t.Errorf("%+v", got)
	}
}
