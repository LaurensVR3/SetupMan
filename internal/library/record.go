package library

// Telemetry recording for games that write no telemetry files of their own (AC, spec D-204).
// While a session is recorded, SetupMan reads the game's live data 50 times per second and keeps it
// in memory; after laps (see saveDue) and when the session ends, it saves the session so far as a MoTeC file
// in %APPDATA%\SetupMan\telemetry\recorded\<game>, named like ACC's files (track, car, laps so far,
// time of the save) and replacing its previous save. The Telemetry pages then index and show these
// files exactly like ACC's.

import (
	"errors"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"setupman/internal/game"
	"setupman/internal/motec"
)

const (
	recordHz   = 50
	recordIdle = 250 * time.Millisecond // menus, pause, replay: look less often
)

// recordFolder is where SetupMan keeps the telemetry it records for a game.
func (l *Library) recordFolder(id string) string {
	if l.TelemetryDir == "" {
		return ""
	}
	return filepath.Join(l.TelemetryDir, "recorded", id)
}

// recording holds one session's samples (one column per written channel, all at recordHz).
type recording struct {
	id, dir    string
	car, track string
	kind       string
	started    time.Time // first live sample
	names      []string  // written channels
	units      []string
	src        []int // their place in the reader's values
	cols       [][]float32
	time       int // column of TIME
	lapsAt     int // reader value: laps completed (-1 = none)
	lastAt     int // reader value: last lap ms (-1 = none)
	runAt      int // reader value: counts recordings, each gets its own file (rally stages, D-228; -1 = one file per session)
	run        float32

	fix          *lapFix // a line crossing whose lap time is still to be made exact
	unsaved      bool    // a lap was completed since the latest save (sampling loop only)
	saveMu       sync.Mutex
	saved        string // file name of the latest save ("" = none yet)
	samplesSaved int    // samples in the latest save
}

// lapFix: after a line crossing, the game reports the lap's exact time a moment later. The sample
// before the crossing is then set so that the lap clock gives exactly that time (motec.Laps works
// the lap time out from the two samples around the crossing).
type lapFix struct {
	at       int     // first sample after the crossing
	laps     float32 // laps completed before the crossing
	last     float32 // last lap time (ms) before the crossing
	deadline int     // give up after this sample
}

func (l *Library) startRecord(g game.Game, rec game.TelemetryRecorder) {
	id := g.ID()
	dir := l.recordFolder(id)
	if dir == "" {
		return
	}
	stop := make(chan struct{})
	t := l.tele()
	t.extraMu.Lock()
	t.extras["rec:"+id] = stop
	t.extraMu.Unlock()
	t.extraWG.Add(1)
	go l.runRecord(g, rec, dir, stop)
}

// runRecord samples the game from the first live reading. Samples are placed on an exact 50 Hz grid
// of real time: when a reading comes late, the samples in between hold its values and the lap clock is
// carried on to each sample's time. The file's times are then real times, which links its laps to the
// recorded laps (telemetry.Match).
func (l *Library) runRecord(g game.Game, rec game.TelemetryRecorder, dir string, stop chan struct{}) {
	defer l.tele().extraWG.Done()
	defer guard("telemetry recording")
	chans := rec.RecordChannels()
	vals := make([]float32, len(chans))
	r := &recording{id: g.ID(), dir: dir, time: -1, lapsAt: -1, lastAt: -1, runAt: -1}
	for i, c := range chans {
		switch c.Name {
		case "_LAPS":
			r.lapsAt = i
		case "_LAST_LAP":
			r.lastAt = i
		case "_RUN":
			r.runAt = i
		}
		if strings.HasPrefix(c.Name, "_") {
			continue
		}
		if c.Name == "TIME" {
			r.time = len(r.names)
		}
		r.names, r.units, r.src = append(r.names, c.Name), append(r.units, c.Unit), append(r.src, i)
		r.cols = append(r.cols, nil)
	}
	if r.time < 0 {
		log.Printf("telemetry recording %s: no lap clock", r.id)
		return
	}
	var rd game.ExtraReader
	var saving sync.WaitGroup
	defer func() {
		if rd != nil {
			rd.Close()
		}
		saving.Wait()
		l.saveRecording(r, r.snap()) // the session so far, when it ends or SetupMan quits
	}()

	// save writes the session so far when that is due; not on the sampling loop (takes a moment).
	save := func() {
		r := r // the recording now: a new one may begin while this one is saved
		if !r.unsaved || !r.saveMu.TryLock() {
			return
		}
		if !saveDue(len(r.cols[r.time]), r.samplesSaved, l.Live() == game.LiveDriving) {
			r.saveMu.Unlock()
			return
		}
		r.unsaved = false
		cols := r.snap()
		saving.Add(1)
		go func() {
			defer saving.Done()
			defer r.saveMu.Unlock()
			l.saveRecordingLocked(r, cols)
		}()
	}

	const dt = 1.0 / recordHz
	driven := 0.0      // seconds since the first live reading
	var last time.Time // previous reading
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
		}
		if l.Settings().GameOrDefault(r.id).ExtraLogOff {
			return // switched off in Settings during the session
		}
		if rd == nil {
			x, err := rec.OpenRecord()
			if err != nil {
				timer.Reset(2 * time.Second)
				continue
			}
			rd = x
		}
		live, ok := rd.Read(vals)
		if !ok {
			rd.Close()
			rd, last = nil, time.Time{}
			timer.Reset(2 * time.Second)
			continue
		}
		if r.runAt >= 0 && vals[r.runAt] != r.run {
			if old := r; !old.started.IsZero() { // the stage is over or was restarted
				saving.Add(1)
				go func(cols [][]float32) {
					defer saving.Done()
					l.saveRecording(old, cols)
				}(old.snap())
				r = old.next()
				driven, last = 0, time.Time{}
			}
			r.run = vals[r.runAt]
		}
		now := time.Now()
		if r.started.IsZero() {
			if !live {
				timer.Reset(recordIdle)
				continue
			}
			r.started = now
			if ts, ok := g.(game.TelemetrySource); ok {
				if t, ok := ts.Telemetry(); ok {
					r.car, r.track, r.kind = t.Car, t.Track, t.Session
					if t.TeleTrack != "" {
						r.track = t.TeleTrack // the name the game's own telemetry files use (D-328)
					}
				}
			}
			if r.runAt >= 0 {
				driven = r.beforeStart(vals, dt)
			}
			log.Printf("telemetry recording started for %s (%s, %s)", r.id, r.track, r.car)
		}
		if !last.IsZero() {
			driven += min(now.Sub(last).Seconds(), 1) // a reading over a second late (PC busy): the gap is left out
		}
		last = now
		if !live {
			r.hold(driven, dt) // paused: the time runs on (so the file's times stay real times), the car stands
			save()
			timer.Reset(recordIdle)
			continue
		}
		clock := vals[r.src[r.time]]
		for n := len(r.cols[r.time]); float64(n)*dt <= driven || n == 0; n++ {
			back := float32(driven - float64(n)*dt) // how long before this reading the sample is
			for c, i := range r.src {
				v := vals[i]
				if c == r.time {
					v = clock - back
				}
				r.cols[c] = append(r.cols[c], v)
			}
			if r.crossed(n) && r.lapsAt >= 0 && r.lastAt >= 0 {
				r.fix = &lapFix{at: n, laps: vals[r.lapsAt], last: vals[r.lastAt], deadline: n + 3*recordHz}
			}
		}
		if r.fixLap(vals, dt) {
			r.unsaved = true
		}
		save()
		timer.Reset(time.Until(now.Add(time.Second / recordHz)))
	}
}

// next is an empty recording with the same channels.
func (r *recording) next() *recording {
	return &recording{id: r.id, dir: r.dir, names: r.names, units: r.units, src: r.src, cols: make([][]float32, len(r.cols)),
		time: r.time, lapsAt: r.lapsAt, lastAt: r.lastAt, runAt: r.runAt, run: r.run}
}

// beforeStart puts two seconds of standing still before a stage, with a clock that goes back at its start: so
// the start line is a line crossing, as in a lap. It returns the seconds recorded.
func (r *recording) beforeStart(vals []float32, dt float64) float64 {
	const n = 2 * recordHz
	for i := 0; i < n; i++ {
		for c, src := range r.src {
			v := vals[src]
			switch r.names[c] {
			case "TIME":
				v = 10 + float32(float64(i)*dt)
			case "SPEED":
				v = 0
			}
			r.cols[c] = append(r.cols[c], v)
		}
	}
	r.started = r.started.Add(-n * time.Second / recordHz)
	return float64(n) * dt
}

// saveDue: whether to save the session so far after a lap. Every save writes the whole session again, so
// saving after every lap of a long race wrote many times its size (a 24 hour race: about 200 GB).
// While driving it is saved once it has grown by a quarter (all saves together are then about five times the
// final file), in the pits and menus after any new lap.
func saveDue(samples, saved int, driving bool) bool {
	return !driving || samples-saved >= saved/4
}

// hold adds samples up to time t while the game is paused or in a replay: the values of the last
// sample, the lap clock stopped (as the game's), speed 0 (so no distance is added).
func (r *recording) hold(t, dt float64) {
	for n := len(r.cols[r.time]); float64(n)*dt <= t; n++ {
		for c, name := range r.names {
			v := r.cols[c][n-1]
			if name == "SPEED" {
				v = 0
			}
			r.cols[c] = append(r.cols[c], v)
		}
	}
}

// crossed tells whether the lap clock went back to zero at sample n (a line crossing).
func (r *recording) crossed(n int) bool {
	c := r.cols[r.time]
	return n > 0 && c[n] < c[n-1]-0.5
}

// fixLap makes the lap time of a pending crossing exact once the game reports it; true = a lap was
// completed (the crossing is handled, fixed or not).
func (r *recording) fixLap(vals []float32, dt float64) bool {
	f := r.fix
	if f == nil {
		return false
	}
	c := r.cols[r.time]
	n := len(c)
	lastMs := vals[r.lastAt]
	if vals[r.lapsAt] == f.laps && lastMs == f.last && n <= f.deadline {
		return false // not reported yet
	}
	r.fix = nil
	if vals[r.lapsAt] > f.laps && lastMs > 0 {
		prev := lastMs/1000 - float32(dt) + c[f.at]
		if math.Abs(float64(prev-c[f.at-1])) < 0.1 { // only a small correction; else leave the samples as they are
			c[f.at-1] = prev
		}
	}
	return true
}

// snap returns the columns as they are now (taken on the sampling loop). The samples in it are
// not changed any more, so a save can write them while the sampling goes on.
func (r *recording) snap() [][]float32 {
	out := make([][]float32, len(r.cols))
	for i, c := range r.cols {
		out[i] = c[:len(c):len(c)]
	}
	return out
}

// saveRecording saves the session so far (waits for a save that is going on).
func (l *Library) saveRecording(r *recording, cols [][]float32) {
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	l.saveRecordingLocked(r, cols)
}

// saveRecordingLocked writes the samples as a new file and removes the previous save.
func (l *Library) saveRecordingLocked(r *recording, cols [][]float32) {
	n := len(cols[r.time])
	if n < 2*recordHz || n == r.samplesSaved || r.car == "" || r.track == "" {
		return // nothing new, or nothing worth keeping (under 2 s)
	}
	chans := make([]motec.WriteChannel, len(r.names))
	for i, name := range r.names {
		chans[i] = motec.WriteChannel{Name: name, Unit: r.units[i], Hz: recordHz, Data: cols[i]}
	}
	clock := chans[r.time].Data
	var crossings []float64
	for i := 1; i < n; i++ {
		if clock[i] < clock[i-1]-0.5 {
			crossings = append(crossings, float64(i)/recordHz-float64(clock[i]))
		}
	}
	laps := max(0, len(crossings)-1)
	if r.runAt >= 0 && laps == 0 {
		return // a stage that was not finished
	}
	// the time in the name is the end of the samples, as in ACC's names: the index takes the start of
	// the session as that time minus the file's length (telemetry.IndexFile)
	end := r.started.Add(time.Duration(n) * time.Second / recordHz)
	name := recordName(r.track, r.car, laps, end)
	if name == r.saved {
		name = recordName(r.track, r.car, laps, end.Add(time.Second))
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		log.Printf("telemetry recording: %v", err)
		return
	}
	info := motec.WriteInfo{Date: r.started.Format("02/01/2006"), Time: r.started.Format("15:04:05"),
		Vehicle: r.car, Venue: r.track, Session: r.kind, Comment: "Recorded by SetupMan"}
	tmp := filepath.Join(r.dir, name+".part")
	f, err := os.Create(tmp)
	if err != nil {
		log.Printf("telemetry recording: %v", err)
		return
	}
	err = motec.Write(f, info, chans)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(r.dir, name))
	}
	if err != nil {
		os.Remove(tmp)
		log.Printf("telemetry recording: %v", err)
		return
	}
	if lx, err := os.Create(filepath.Join(r.dir, strings.TrimSuffix(name, ".ld")+".ldx")); err == nil { // lap markers for MoTeC i2
		motec.WriteLDX(lx, crossings)
		lx.Close()
	}
	if r.saved != "" && r.saved != name {
		removeSoon(filepath.Join(r.dir, r.saved), filepath.Join(r.dir, strings.TrimSuffix(r.saved, ".ld")+".ldx"))
	}
	r.saved, r.samplesSaved = name, n
	if g := l.game(r.id); g != nil && !onlyRecorded(g) {
		l.teleChanged(r.id) // its folder is not the one watched: the game's own is (D-328)
	}
}

// removeSoon removes an earlier save. Windows refuses while the telemetry index is reading that file (it
// does so when the save appears), which left the earlier save behind as a second session: then it is tried
// again every few seconds for two minutes.
func removeSoon(paths ...string) {
	var left []string
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			left = append(left, p)
		}
	}
	if len(left) == 0 {
		return
	}
	go func() {
		for try := 0; try < 60 && len(left) > 0; try++ {
			time.Sleep(2 * time.Second)
			keep := left[:0]
			for _, p := range left {
				if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
					keep = append(keep, p)
				}
			}
			left = keep
		}
		for _, p := range left {
			log.Printf("telemetry recording: earlier save %s could not be removed", filepath.Base(p))
		}
	}()
}

// recordName is a file name like ACC's: <track>-<car>-<laps>-<yyyy.mm.dd-hh.mm.ss>.ld, with the
// time of the save. A dash inside a car or track id (some mods) becomes "~" (telemetry.ParseName
// turns it back).
func recordName(track, car string, laps int, at time.Time) string {
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "-", "~")
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(`\/:*?"<>|`, r) || r < 32 {
				return '_'
			}
			return r
		}, s)
	}
	return clean(track) + "-" + clean(car) + "-" + strconv.Itoa(laps) + "-" + at.Format("2006.01.02-15.04.05") + ".ld"
}
