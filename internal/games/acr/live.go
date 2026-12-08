package acr

import (
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
)

const (
	program      = "acr.exe"
	physicsPage  = `Local\acpmf_physics`
	graphicsPage = `Local\acpmf_graphics`
	staticPage   = `Local\acpmf_static`
)

// read takes one sample for driving detection and lap (stage) recording.
func (g *Game) read() acc.Sample {
	ph, err := acc.ReadShared(physicsPage, physicsSize)
	if err != nil {
		return acc.Sample{}
	}
	gr, err := acc.ReadShared(graphicsPage, graphicsSize)
	if err != nil {
		return acc.Sample{}
	}
	st, err := acc.ReadShared(staticPage, staticSize)
	if err != nil {
		return acc.Sample{}
	}
	start, _ := gamekit.StartedAt(program)
	if g.old.is(start, i32(ph, 0)) {
		g.stage.reset()
		return acc.Sample{}
	}
	return g.sample(ph, gr, st, time.Now())
}

// leftover: AC and ACC use pages with the same names, and those stay readable after the game closed. Until the
// physics move on after AC Rally started, they may be another game's (2026-12-01: an MX-5 on a kart track in AC Rally).
type leftover struct {
	start  time.Time
	packet int
	moved  bool
}

func (l *leftover) is(start time.Time, packet int) bool {
	if !start.Equal(l.start) {
		*l = leftover{start: start, packet: packet}
	}
	l.moved = l.moved || packet != l.packet
	return !l.moved
}

func (g *Game) sample(ph, gr, st []byte, now time.Time) acc.Sample {
	v := g.stage.update(ph, gr, now)
	s := acc.Sample{OK: true, Status: 3, Speed: float32(f32(ph, 28))} // 3: paused, in a menu or in service
	if v.live {
		s.Status = 2
	}
	car, track := wstr(st, sCar, 33), wstr(st, sTrack, 33)
	if key := car + "|" + track; key != "|" && key != g.named { // the raw names, to check them against the setups (R-44)
		g.named = key
		log.Printf("acr live data: car %q, stage %q, length %.0f m", car, track, f32(st, sLength))
	}
	t := game.Telemetry{Live: v.live, Session: "stage", Stage: true, Car: g.setupName(car, true), Track: g.setupName(track, false),
		CompletedLaps: v.done, LastLapMs: v.lastMs, TC: -1, ABS: -1, Map: -1}
	if v.phase == running {
		t.CurrentLapMs = v.ms
	}
	t.CurrentKnown = true
	if v.done > 0 {
		t.LapEndAt = v.finishAt
	}
	if air, road := celsius(f32(ph, 288)), celsius(f32(ph, 292)); air > -40 && air < 60 && road > -40 && road < 80 && (air != 0 || road != 0) {
		t.AirTemp, t.RoadTemp, t.TempsKnown = air, road, true
	}
	t.Pressures, t.PressuresKnown = plausible(ph, 88, 5, 60)
	if b := f32(ph, 564); b > 0 && b < 1 {
		t.BrakeBias, t.BiasKnown = b, true
	}
	s.T = t
	return s
}

func plausible(b []byte, off int, lo, hi float64) (v [4]float64, ok bool) {
	for i := range v {
		if v[i] = f32(b, off+4*i); !(v[i] >= lo && v[i] <= hi) {
			return [4]float64{}, false
		}
	}
	return v, true
}

// setupName returns the name the save file uses for a car or stage, when the live data writes it differently
// ("Hyundai i20 N Rally2" for "HyundaiI20NRally2").
func (g *Game) setupName(s string, car bool) string {
	if s == "" {
		return ""
	}
	cars, tracks := g.names()
	if c, ok := cars[plain(s)]; ok && car {
		return c.ID
	}
	if t, ok := tracks[plain(s)]; ok && !car {
		return t.ID
	}
	return s
}

// names reads the cars and stages of the save file again when it changed: plain name → car or stage.
func (g *Game) names() (cars map[string]game.Car, tracks map[string]game.Track) {
	g.namesMu.Lock()
	defer g.namesMu.Unlock()
	d := g.Detect()
	if d.Folder == "" {
		return g.cars, g.tracks
	}
	st, err := os.Stat(d.Folder + string(os.PathSeparator) + SaveFile)
	if err != nil || st.ModTime().Equal(g.namesAt) {
		return g.cars, g.tracks
	}
	g.namesAt, g.cars, g.tracks = st.ModTime(), map[string]game.Car{}, map[string]game.Track{}
	if scan, err := g.Scan(d.Folder); err == nil {
		for _, c := range scan.Cars {
			g.cars[plain(c.ID)] = game.Car{ID: c.ID, Name: c.Name, Brand: c.Brand, Class: c.Class}
			for _, t := range c.Tracks {
				g.tracks[plain(t.ID)] = game.Track{ID: t.ID, Name: t.Name}
			}
		}
	}
	return g.cars, g.tracks
}

// CarInfo and TrackName give readable names for cars and stages that have no setup of their own, such as
// telemetry of a stage driven with another car's setups (the stage ids are stored in lower case).
func (g *Game) CarInfo(id string) (name, brand, cls string) {
	cars, _ := g.names()
	if c, ok := cars[plain(id)]; ok {
		return c.Name, c.Brand, c.Class
	}
	n := gamekit.Words(id)
	return n, strings.Fields(n + " ?")[0], class(id)
}

// TrackName returns a stage's readable name.
func (g *Game) TrackName(id string) string {
	_, tracks := g.names()
	if t, ok := tracks[plain(id)]; ok {
		return t.Name
	}
	return gamekit.Words(id)
}

// SameCar: the live data writes "VW Polo GTI R5", the save file "VWPoloGTIR5".
func (g *Game) SameCar(a, b string) bool { return plain(a) == plain(b) }

// plain reduces a name to lower-case letters and digits, accents dropped: the live data writes
// "Sweden Ransbysätter East", a save file may not use the accent.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, accents.Replace(strings.ToLower(s)))
}

var accents = strings.NewReplacer("ä", "a", "á", "a", "à", "a", "â", "a", "å", "a", "ö", "o", "ó", "o", "ò", "o", "ô", "o", "ø", "o",
	"ü", "u", "ú", "u", "ù", "u", "û", "u", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i",
	"ñ", "n", "ç", "c", "ß", "ss")

// Telemetry returns the latest live-data snapshot (D-228). A stage counts as a lap.
func (g *Game) Telemetry() (game.Telemetry, bool) { return g.live.Telemetry() }

// RecordChannels, OpenRecord, ExtraChannels, OpenExtra: AC Rally writes no telemetry of its own.
func (g *Game) RecordChannels() []game.ExtraChannel   { return channels(recordFields) }
func (g *Game) OpenRecord() (game.ExtraReader, error) { return g.open(recordFields, true) }
func (g *Game) ExtraChannels() []game.ExtraChannel    { return channels(extraFields) }
func (g *Game) OpenExtra() (game.ExtraReader, error)  { return g.open(extraFields, false) }

func channels(fields []field) []game.ExtraChannel {
	out := make([]game.ExtraChannel, len(fields))
	for i, f := range fields {
		out[i] = game.ExtraChannel{Name: f.name, Unit: f.unit}
	}
	return out
}

type liveReader struct {
	g      *Game
	fields []field
	record bool
	ph, gr *acc.View
	prev   view
	first  bool
	checks time.Time
}

func (g *Game) open(fields []field, record bool) (game.ExtraReader, error) {
	if _, ok := gamekit.StartedAt(program); !ok {
		return nil, errors.New("AC Rally is not running")
	}
	ph, err := acc.OpenView(physicsPage, physicsSize)
	if err != nil {
		return nil, err
	}
	gr, err := acc.OpenView(graphicsPage, graphicsSize)
	if err != nil {
		ph.Close()
		return nil, err
	}
	return &liveReader{g: g, fields: fields, record: record, ph: ph, gr: gr, first: true, checks: time.Now()}, nil
}

func (r *liveReader) Read(dst []float32) (live, ok bool) {
	now := time.Now()
	if now.Sub(r.checks) > 5*time.Second { // the pages stay readable after the game closes
		r.checks = now
		if _, ok := gamekit.StartedAt(program); !ok {
			return false, false
		}
	}
	ph, gr := r.ph.Read(), r.gr.Read()
	v := r.g.stage.update(ph, gr, now)
	if r.first {
		r.prev, r.first = v, false
	}
	values(r.fields, ph, gr, dst)
	if r.record {
		live = v.record(dst, r.prev)
	} else {
		live = v.extra(dst)
	}
	r.prev = v
	return live, true
}

func (r *liveReader) Close() {
	r.ph.Close()
	r.gr.Close()
}
