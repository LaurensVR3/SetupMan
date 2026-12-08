package acr

// AC Rally's live data (spec D-228). Not documented by the makers; the layout and what the game really fills
// were established by the community and are written down in these projects (facts only, no code was taken):
// py-assettocorsa-rally (MIT), AC_Rally_Telemery by Zillionnn (MIT), acr_telemetry by decnet100, acr-overlay by
// FlorentDChamps, ac-telemetry by nobonobo. The pages have ACC's names and layout, but the game leaves most of
// the graphics page empty: no status, no lap count, no time in milliseconds. Filled are the clock as a text,
// the distance along the stage and the car's position.
//
//	graphics: packetId 0 · current time (text "m:ss.mmm") 12 · distance 156 (m) · carCoordinates[0] 256
//	static:   car 68 · stage 134 · stage length 520 (m)
//	physics:  packetId 0 · gas 4 · brake 8 · fuel 12 · gear 16 · rpm 20 · steer 24 · speed 28 · accG 44 ·
//	          wheelSlip 56 · wheelLoad 72 · pressure 88 · tyre core 152 · suspension travel 184 · tc 204 ·
//	          heading 208 · pitch 212 · roll 216 · abs 252 · air 288 · road 292 · angular velocity 296 ·
//	          brake temp 348 · clutch 364 · brake bias 564 · slip ratio 640 · slip angle 656 · water 712
//
// Temperatures are in kelvin. The clock stands at 0 on the start line, runs from the moment the line is crossed
// and stops on the finish line while the car rolls on (about 200 m). A pause stops clock and distance together.
// In a pause and in a replay the physics page is blank or stands still.

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	physicsSize  = 716
	graphicsSize = 268
	staticSize   = 524

	gClock, gDistance, gPos = 12, 156, 256
	sCar, sTrack, sLength   = 68, 134, 520
)

func i32(b []byte, o int) int { return int(int32(binary.LittleEndian.Uint32(b[o:]))) }
func f32(b []byte, o int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[o:])))
}

// wstr reads a zero-terminated UTF-16 text of at most n characters.
func wstr(b []byte, o, n int) string {
	var u []uint16
	for i := 0; i < n; i++ {
		c := binary.LittleEndian.Uint16(b[o+2*i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return strings.TrimSpace(string(utf16.Decode(u)))
}

// clock reads "03:25.417" or "1:03:25.417" as milliseconds.
func clock(s string) (ms int, ok bool) {
	p := strings.Split(s, ":")
	if len(p) < 2 || len(p) > 3 {
		return 0, false
	}
	sec, err := strconv.ParseFloat(p[len(p)-1], 64)
	if err != nil || sec < 0 || sec >= 60 {
		return 0, false
	}
	total := 0
	for _, x := range p[:len(p)-1] {
		v, err := strconv.Atoi(x)
		if err != nil || v < 0 || v > 999 {
			return 0, false
		}
		total = total*60 + v
	}
	return total*60_000 + int(math.Round(sec*1000)), true
}

func celsius(v float64) float64 {
	if v > 150 { // kelvin
		return v - 273.15
	}
	return v
}

// Phases of a stage.
const (
	waiting  = iota // the clock already ran when SetupMan first looked: wait for the next start
	ready           // clock at 0, at the start or in service
	running         // between the start and the finish line
	finished        // the clock has stopped on the finish line
)

const (
	frozenFor  = 200 * time.Millisecond // the clock stands still this long …
	rolledOn   = 2.0                    // … while the car moves on this far (m): the finish line
	finishTail = 3 * time.Second        // what is still recorded after the finish
	staleAfter = 1500 * time.Millisecond
)

// stage follows the clock. It is fed by everything that reads the pages (the recorder 50 times a second, the
// extra log, SetupMan's own check every few seconds) and works with any of these rhythms.
type stage struct {
	mu sync.Mutex

	phase     int
	ms        int     // the clock
	lastMs    int     // the latest finished stage
	done      int     // stages finished since the game started
	run       int     // counts recordings: a new one after every finish or restart
	frozenAt  float64 // distance where the clock was last seen to run
	changedAt time.Time
	endedAt   time.Time
	finishAt  time.Time // the clock last moved: the finish line crossing, to one reading (D-305)
	tailOver  bool

	packet   int
	packetAt time.Time
	seen     bool
}

// view is the state one reading left behind.
type view struct {
	live        bool // the car is being simulated (no pause, replay or menu)
	phase       int
	ms, lastMs  int
	done, run   int
	sinceFinish time.Duration
	finishAt    time.Time // the latest finish line crossing (zero: none yet)
}

// reset forgets everything: the game started anew.
func (s *stage) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase, s.ms, s.lastMs, s.done = waiting, 0, 0, 0
	s.finishAt = time.Time{}
	s.run++
	s.tailOver, s.seen, s.packet = false, false, 0
}

// update takes one reading.
func (s *stage) update(ph, gr []byte, now time.Time) view {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ph) < physicsSize || len(gr) < graphicsSize {
		return view{phase: s.phase, lastMs: s.lastMs, done: s.done, run: s.run, finishAt: s.finishAt}
	}
	p := i32(ph, 0)
	fresh := s.seen && p != s.packet
	if p != s.packet || !s.seen {
		s.seen = s.packet != 0 || s.seen
		s.packet, s.packetAt = p, now
	}
	live := s.seen && now.Sub(s.packetAt) < staleAfter && (f32(ph, 72) != 0 || f32(ph, 80) != 0 || i32(ph, 20) > 0)
	ms, ok := clock(wstr(gr, gClock, 15))
	dist := f32(gr, gDistance)
	if ok {
		s.step(ms, dist, live, fresh, now)
	}
	if s.phase == finished && !s.tailOver && now.Sub(s.endedAt) > finishTail {
		s.tailOver = true
		s.run++ // the recording of this run ends here
	}
	return view{live: live, phase: s.phase, ms: s.ms, lastMs: s.lastMs, done: s.done, run: s.run, sinceFinish: now.Sub(s.endedAt), finishAt: s.finishAt}
}

// step moves on with the clock. fresh: the physics moved on since the previous reading (a replay runs the clock too).
func (s *stage) step(ms int, dist float64, live, fresh bool, now time.Time) {
	switch {
	case ms == 0:
		if s.phase == running || (s.phase == finished && !s.tailOver) { // restarted or left
			s.run++
		}
		s.phase = ready
	case s.phase == ready && ms > 5000: // SetupMan missed the start, or a replay
		s.phase = waiting
	case s.phase == ready && live && fresh:
		s.phase, s.tailOver = running, false
		s.frozenAt, s.changedAt = dist, now
	case s.phase == running && ms < s.ms-500: // the clock went back without showing 0: restarted
		s.run++
		s.phase = waiting
		if ms < 2000 {
			s.phase = running
		}
		s.frozenAt, s.changedAt = dist, now
	case s.phase == running && ms > s.ms:
		s.frozenAt, s.changedAt = dist, now
	case s.phase == running && live && now.Sub(s.changedAt) >= frozenFor && dist-s.frozenAt >= rolledOn:
		s.phase, s.endedAt = finished, now
		s.finishAt = s.changedAt // the finish is noticed only once the clock stood still a while
		s.lastMs = ms
		s.done++
	case s.phase == finished && ms != s.ms: // another run began without showing 0 in between
		s.phase = waiting
	}
	s.ms = ms
}

// field is one value of the live data.
type field struct {
	name, unit string
	page       byte // 'p' physics, 'g' graphics, 'k' physics in kelvin, 'v' from the stage
	off        int
	isInt      bool
	scale, add float64
}

func perWheel(f []field, name, unit string, page byte, off int, scale float64, suffix [4]string) []field {
	for i, s := range suffix {
		f = append(f, field{name: name + "_" + s, unit: unit, page: page, off: off + 4*i, scale: scale})
	}
	return f
}

// recordFields: the MoTeC channels, with the names ACC's files use. "_" channels are for the recorder only.
var recordFields = func() []field {
	f := []field{
		{name: "TIME", unit: "s", page: 'v'}, {name: "_LAPS", page: 'v'}, {name: "_LAST_LAP", unit: "ms", page: 'v'}, {name: "_RUN", page: 'v'},
		{name: "SPEED", unit: "m/s", page: 'p', off: 28, scale: 1 / 3.6},
		{name: "THROTTLE", unit: "%", page: 'p', off: 4, scale: 100},
		{name: "BRAKE", unit: "%", page: 'p', off: 8, scale: 100},
		{name: "CLUTCH", unit: "%", page: 'p', off: 364, scale: 100},
		{name: "STEER", unit: "%", page: 'p', off: 24, scale: 100},
		{name: "GEAR", page: 'p', off: 16, isInt: true, scale: 1, add: -1},
		{name: "RPMS", unit: "rpm", page: 'p', off: 20, isInt: true, scale: 1},
		{name: "TC", page: 'p', off: 204, scale: 1},
		{name: "ABS", page: 'p', off: 252, scale: 1},
		{name: "G_LAT", unit: "G", page: 'p', off: 44, scale: 1},
		{name: "G_LON", unit: "G", page: 'p', off: 52, scale: 1},
		{name: "ROTY", unit: "rad/s", page: 'p', off: 300, scale: 1},
	}
	w := [4]string{"LF", "RF", "LR", "RR"}
	f = perWheel(f, "SUS_TRAVEL", "mm", 'p', 184, 1000, w)
	f = perWheel(f, "BRAKE_TEMP", "C", 'k', 348, 1, w)
	f = perWheel(f, "TYRE_PRESS", "psi", 'p', 88, 1, w)
	return perWheel(f, "TYRE_TAIR", "C", 'k', 152, 1, w)
}()

// extraFields: the extra log. The game models no fuel use, tyre wear or ride height (always 0).
var extraFields = func() []field {
	f := []field{
		{name: "LAP", page: 'v'}, {name: "LAP_TIME", unit: "ms", page: 'v'}, {name: "LAST_LAP", unit: "ms", page: 'v'},
		{name: "STAGE_DIST", unit: "m", page: 'g', off: gDistance, scale: 1},
		{name: "HEADING", unit: "rad", page: 'p', off: 208, scale: 1},
		{name: "PITCH", unit: "rad", page: 'p', off: 212, scale: 1},
		{name: "ROLL", unit: "rad", page: 'p', off: 216, scale: 1},
		{name: "AIR_TEMP", unit: "°C", page: 'k', off: 288, scale: 1},
		{name: "ROAD_TEMP", unit: "°C", page: 'k', off: 292, scale: 1},
		{name: "WATER_TEMP", unit: "°C", page: 'k', off: 712, scale: 1},
		{name: "BRAKE_BIAS", page: 'p', off: 564, scale: 1},
	}
	w := [4]string{"FL", "FR", "RL", "RR"}
	f = perWheel(f, "WHEEL_SLIP", "", 'p', 56, 1, w)
	f = perWheel(f, "WHEEL_LOAD", "N", 'p', 72, 1, w)
	f = perWheel(f, "SLIP_RATIO", "", 'p', 640, 1, w)
	f = perWheel(f, "SLIP_ANGLE", "", 'p', 656, 1, w)
	return append(f,
		field{name: "POS_X", unit: "m", page: 'g', off: gPos, scale: 1},
		field{name: "POS_Y", unit: "m", page: 'g', off: gPos + 4, scale: 1},
		field{name: "POS_Z", unit: "m", page: 'g', off: gPos + 8, scale: 1})
}()

// values fills dst with the fields that come straight from the pages.
func values(fields []field, ph, gr []byte, dst []float32) {
	for i, f := range fields {
		b := ph
		switch f.page {
		case 'v':
			continue
		case 'g':
			b = gr
		}
		v := 0.0
		if f.isInt {
			v = float64(i32(b, f.off))
		} else {
			v = f32(b, f.off)
		}
		if f.page == 'k' {
			v = celsius(v)
		}
		v = v*f.scale + f.add
		if math.IsNaN(v) || math.IsInf(v, 0) {
			v = 0
		}
		dst[i] = float32(v)
	}
}

// record fills a reading of the recorder and says whether it belongs in a recording: the run and the
// moments after its finish. prev are the stages counted at the reading before: the count follows one reading
// after the clock, so the recorder makes the lap time exact (record.go, fixLap).
func (v view) record(dst []float32, prev view) (live bool) {
	dst[1], dst[2], dst[3] = float32(prev.done), float32(prev.lastMs), float32(v.run)
	switch {
	case v.phase == running:
		dst[0] = float32(v.ms) / 1000
		return v.live
	case v.phase == finished && v.sinceFinish <= finishTail:
		dst[0] = float32(v.sinceFinish.Seconds()) // the clock restarts at the finish line: the end of the lap
		return v.live
	}
	dst[0] = 0
	return false
}

// extra fills the lap columns of the extra log. Before the start the lap time is 5 s, so the start is seen as
// the clock going back.
func (v view) extra(dst []float32) (live bool) {
	dst[0], dst[2] = float32(v.done), float32(v.lastMs)
	switch v.phase {
	case running:
		dst[1] = float32(v.ms)
	case finished:
		dst[1] = 0
	default:
		dst[1] = 5000
	}
	return v.live
}
