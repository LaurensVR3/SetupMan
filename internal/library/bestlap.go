package library

// Realistic best lap (spec D-314): the fastest lap that can be pieced together from the laps of one
// setup version, by default of one session (same track conditions), joined only where the car was
// in the same state on both laps (telemetry.BestLap). Lap analysis shows it as one more lap.
// Worked out only when a page asks for it, never while driving (D-13); the last few are kept.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"setupman/internal/history"
	"setupman/internal/store"
	"setupman/internal/telemetry"
)

const (
	bestPoolMax = 60 // fastest laps used at most (each one is read from its MoTeC file)
	bestKeep    = 2  // realistic best laps kept in memory (each holds its laps, several MB)
)

// bestChannels are what the join check needs of every lap.
var bestChannels = []string{"SPEED", "GEAR", "THROTTLE", "BRAKE", "G_LAT", "ROTY"}

// ErrBestTooFew: a realistic best lap needs at least two laps.
var ErrBestTooFew = errors.New("a realistic best lap needs at least two valid full laps with this setup version")

// BestPieceView is one stretch of the realistic best lap and the lap that drove it.
type BestPieceView struct {
	telemetry.BestPiece
	FileID    int64     `json:"fileId"`
	N         int       `json:"n"`
	LapID     int64     `json:"lapId"` // its recorded lap (for its video)
	Lap       int       `json:"lap"`   // its number in its session
	LapMs     int       `json:"lapMs"`
	StartedAt time.Time `json:"startedAt"` // its session's start
	At        float64   `json:"at"`        // seconds into the realistic best lap where it begins
	Exact     bool      `json:"exact"`     // its lap was put on the track by the car position
}

// BestLapView is the realistic best lap of a lap's session (or all sessions) and setup version.
type BestLapView struct {
	Scope     string          `json:"scope"` // "session" or "all"
	LapMs     int             `json:"lapMs"`
	SumMs     int             `json:"sumMs"`  // the sum of the best sectors (not drivable)
	BestMs    int             `json:"bestMs"` // the fastest real lap used
	Best      TeleRef         `json:"best"`
	Laps      int             `json:"laps"`     // laps used
	Sessions  int             `json:"sessions"` // sessions they come from
	Without   int             `json:"withoutPosition"`
	Uncertain int             `json:"uncertain"` // joins not checked with the car position (Q-OL2)
	Length    float64         `json:"length"`
	SetupName string          `json:"setupName,omitempty"`
	CanAll    bool            `json:"canAll"`    // other sessions have laps with this setup version
	Reference bool            `json:"reference"` // this is the reference of its car and track
	Video     bool            `json:"video"`     // made only of laps with a finished recording (Q-OL3)
	CanVideo  bool            `json:"canVideo"`  // at least two of its laps have one
	Pieces    []BestPieceView `json:"pieces"`
}

// bestKept is a worked-out realistic best lap.
type bestKept struct {
	key  string
	view *BestLapView
	res  *telemetry.BestResult
	pool []store.TeleLapRow
	ins  []telemetry.BestIn
}

// bestPool returns the laps for the realistic best lap of the lap (fileID, n): valid full laps
// with data and the same setup version, of its session or (all) of every session; fastest first.
func (l *Library) bestPool(fileID int64, n int, all bool) (pool []store.TeleLapRow, canAll bool, err error) {
	f, err := l.db.TelemetryFile(fileID)
	if err != nil {
		return nil, false, err
	}
	if f == nil {
		return nil, false, history.ErrNotFound
	}
	rows, err := l.db.TelemetryTrackLaps(f.Game, f.Car, f.Track)
	if err != nil {
		return nil, false, err
	}
	var anchor *store.TeleLapRow
	for i := range rows {
		if rows[i].FileID == fileID && rows[i].N == n {
			anchor = &rows[i]
		}
	}
	if anchor == nil {
		return nil, false, history.ErrNotFound
	}
	usable := func(r *store.TeleLapRow) bool {
		return r.DistM >= 100 && (r.Valid == nil || *r.Valid) && !r.Pit && r.Kind != "stage" && r.Ext == anchor.Ext &&
			r.SetupID == anchor.SetupID && r.VersionID == anchor.VersionID
	}
	same := func(r *store.TeleLapRow) bool {
		return r.SessionFile == anchor.SessionFile && r.SessionID == anchor.SessionID
	}
	for i := range rows {
		r := &rows[i]
		if !usable(r) {
			continue
		}
		if !same(r) && anchor.VersionID != 0 {
			canAll = true
		}
		if (same(r) || all && anchor.VersionID != 0) && len(pool) < bestPoolMax {
			pool = append(pool, *r)
		}
	}
	return pool, canAll, nil
}

func bestKey(pool []store.TeleLapRow, all bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%v", all)
	for _, r := range pool {
		fmt.Fprintf(&b, "|%d:%d:%d", r.FileID, r.N, r.LapMs)
	}
	return b.String()
}

// bestLap works out (or returns the kept) realistic best lap of the lap (fileID, n).
func (l *Library) bestLap(fileID int64, n int, all, video bool) (*bestKept, error) {
	if l.db == nil {
		return nil, ErrNoHistory
	}
	pool, canAll, err := l.bestPool(fileID, n, all)
	if err != nil {
		return nil, err
	}
	// only laps with a finished recording (Q-OL3: the video version is made of laps that can be watched)
	vids := l.readyVideos(pool)
	canVideo := len(vids) >= 2
	if video {
		var keep []store.TeleLapRow
		for _, r := range pool {
			if _, ok := vids[r.LapID]; ok {
				keep = append(keep, r)
			}
		}
		pool = keep
	}
	key := bestKey(pool, all)
	if video {
		key = "video|" + key
	}
	t := l.tele()
	t.cacheMu.Lock()
	for _, k := range t.best {
		if k.key == key {
			t.cacheMu.Unlock()
			return k, nil
		}
	}
	t.cacheMu.Unlock()
	defer freeMemory()

	// read every lap of the pool (each MoTeC file once)
	var ins []telemetry.BestIn
	var used []store.TeleLapRow
	byFile := map[int64][]int{}
	var order []int64
	for i, r := range pool {
		if _, ok := byFile[r.FileID]; !ok {
			order = append(order, r.FileID)
		}
		byFile[r.FileID] = append(byFile[r.FileID], i)
	}
	for _, fid := range order {
		f, err := l.db.TelemetryFile(fid)
		if err != nil || f == nil {
			continue
		}
		laps, err := l.db.TelemetryLaps(fid)
		if err != nil {
			continue
		}
		lf, err := l.teleOpen(f)
		if err != nil {
			continue
		}
		for _, i := range byFile[fid] {
			r := pool[i]
			j := lapIndex(laps, r.N)
			if j < 0 {
				continue
			}
			lap := laps[j]
			extra := l.extraLog(f.Game, lapExtraSession(laps, j, f.SessionID))
			var xlap *telemetry.ExtraLap
			if extra != nil {
				if x, ok := extra.FindLap(lap.LapMs); ok {
					xlap = &x
				}
			}
			d, err := telemetry.ReadLap(lf, lap, bestChannels, extra, xlap)
			if err != nil || len(d.Dist) < 50 {
				continue
			}
			in, ok := bestInput(d, extra, xlap)
			if !ok {
				continue
			}
			ins = append(ins, in)
			used = append(used, r)
		}
		lf.Close()
	}
	if len(ins) < 2 {
		return nil, ErrBestTooFew
	}
	var sectors []float64
	if f, _ := l.db.TelemetryFile(fileID); f != nil {
		if turns, _ := l.turnsOf(f.Game, f.Track); len(turns) > 1 {
			for i := 1; i < len(turns); i++ { // a sector per turn, from halfway between two turns
				sectors = append(sectors, (turns[i-1].At+turns[i].At)/2)
			}
		}
	}
	res := telemetry.BestLap(ins, sectors)
	if res == nil {
		return nil, ErrBestTooFew
	}
	v := &BestLapView{Scope: "session", LapMs: int(math.Round(res.Time * 1000)), SumMs: int(math.Round(res.Sum * 1000)),
		Laps: len(used), Length: res.Length, CanAll: canAll, Video: video, CanVideo: canVideo, Pieces: []BestPieceView{}}
	if all {
		v.Scope = "all"
	}
	sessions := map[[2]int64]bool{}
	for i, r := range used {
		sessions[[2]int64{r.SessionFile, r.SessionID}] = true
		if v.BestMs == 0 || r.LapMs < v.BestMs {
			v.BestMs, v.Best = r.LapMs, TeleRef{FileID: r.FileID, N: r.N}
		}
		if !res.Exact[i] {
			v.Without++
		}
	}
	v.Sessions = len(sessions)
	at := 0.0
	for k, p := range res.Pieces {
		r := used[p.Index]
		v.Pieces = append(v.Pieces, BestPieceView{BestPiece: p, FileID: r.FileID, N: r.N, LapID: r.LapID, Lap: r.Lap, LapMs: r.LapMs,
			StartedAt: r.StartedAt, At: at, Exact: res.Exact[p.Index]})
		if k > 0 && !p.Certain {
			v.Uncertain++
		}
		at += p.T1 - p.T0
	}
	if used[0].SetupID != 0 {
		if s, _ := l.db.Setup(used[0].SetupID); s != nil {
			v.SetupName = s.Name
		}
	}
	kept := &bestKept{key: key, view: v, res: res, pool: used, ins: ins}
	t.cacheMu.Lock()
	t.best = append([]*bestKept{kept}, t.best...)
	if len(t.best) > bestKeep {
		t.best = t.best[:bestKeep]
	}
	t.cacheMu.Unlock()
	return kept, nil
}

// bestInput samples a lap at telemetry.BestHz for the join check.
func bestInput(d *telemetry.LapData, extra *telemetry.ExtraLog, xlap *telemetry.ExtraLap) (telemetry.BestIn, bool) {
	in := telemetry.BestIn{LapS: float64(d.LapMs) / 1000}
	n := int(in.LapS*telemetry.BestHz) + 1
	if float64(n-1)/telemetry.BestHz >= in.LapS {
		n--
	}
	ch := map[string]*telemetry.ChannelData{}
	for i := range d.Channels {
		ch[d.Channels[i].Name] = &d.Channels[i]
	}
	if ch["SPEED"] == nil || n < 50 {
		return in, false
	}
	sample := func(cd *telemetry.ChannelData) []float64 {
		if cd == nil || len(cd.Data) == 0 {
			return nil
		}
		out := make([]float64, n)
		for i := range out {
			out[i] = channelAt(cd, float64(i)/telemetry.BestHz)
		}
		return out
	}
	in.Speed, in.Gear, in.Throttle, in.Brake, in.LatG = sample(ch["SPEED"]), sample(ch["GEAR"]), sample(ch["THROTTLE"]), sample(ch["BRAKE"]), sample(ch["G_LAT"])
	if yaw := sample(ch["ROTY"]); yaw != nil { // how sharply the car turns per metre: the shape of the track
		in.Curv = make([]float64, n)
		for i := range yaw {
			in.Curv[i] = yaw[i] / math.Max(in.Speed[i]/3.6, 5)
		}
	}
	if in.Gear != nil {
		for i := range in.Gear {
			in.Gear[i] = math.Round(in.Gear[i])
		}
	}
	in.Dist = make([]float64, n)
	for i := range in.Dist {
		f := (float64(i)/telemetry.BestHz - d.DistT0) * float64(d.DistHz)
		in.Dist[i] = evenAt(d.Dist, f)
	}
	in.X, in.Z = lapPositionsAt(extra, xlap, n)
	return in, true
}

// channelAt reads a channel at lap time t (seconds), in between samples.
func channelAt(cd *telemetry.ChannelData, t float64) float64 {
	if len(cd.T) == len(cd.Data) && len(cd.T) > 0 {
		// extra-log channels: uneven times
		lo, hi := 0, len(cd.T)-1
		if t <= float64(cd.T[0]) {
			return float64(cd.Data[0])
		}
		if t >= float64(cd.T[hi]) {
			return float64(cd.Data[hi])
		}
		for hi-lo > 1 {
			mid := (lo + hi) / 2
			if float64(cd.T[mid]) <= t {
				lo = mid
			} else {
				hi = mid
			}
		}
		span := float64(cd.T[hi] - cd.T[lo])
		if span <= 0 {
			return float64(cd.Data[lo])
		}
		return float64(cd.Data[lo]) + float64(cd.Data[hi]-cd.Data[lo])*(t-float64(cd.T[lo]))/span
	}
	return evenAt(cd.Data, (t-cd.T0)*float64(cd.Hz))
}

// evenAt reads evenly spaced values at fractional index f (clamped at the ends).
func evenAt(v telemetry.Floats, f float64) float64 {
	n := len(v)
	if n == 0 {
		return 0
	}
	if f <= 0 {
		return float64(v[0])
	}
	i := int(f)
	if i >= n-1 {
		return float64(v[n-1])
	}
	return float64(v[i]) + float64(v[i+1]-v[i])*(f-float64(i))
}

// lapPositionsAt returns the car position at i/BestHz seconds from the extra log (NaN where it has
// none; nil without a log).
func lapPositionsAt(extra *telemetry.ExtraLog, xlap *telemetry.ExtraLap, n int) (xs, zs []float64) {
	if extra == nil || xlap == nil {
		return nil, nil
	}
	xi, zi, ti := extra.Index(telemetry.ExtraPosX), extra.Index(telemetry.ExtraPosZ), extra.Index(telemetry.ExtraLapTime)
	if xi < 0 || zi < 0 || ti < 0 {
		return nil, nil
	}
	var pt, px, pz []float64
	for r := xlap.From; r < xlap.To; r++ {
		x, z := extra.Data[xi][r], extra.Data[zi][r]
		t := float64(extra.Data[ti][r]) / 1000
		if x == 0 && z == 0 || (len(pt) > 0 && t <= pt[len(pt)-1]) {
			continue
		}
		pt, px, pz = append(pt, t), append(px, float64(x)), append(pz, float64(z))
	}
	if len(pt) < 50 {
		return nil, nil
	}
	xs, zs = make([]float64, n), make([]float64, n)
	j := 0
	for i := range xs {
		t := float64(i) / telemetry.BestHz
		for j < len(pt)-2 && pt[j+1] < t {
			j++
		}
		if t < pt[0]-0.3 || t > pt[len(pt)-1]+0.3 || pt[j+1]-pt[j] > 0.5 {
			xs[i], zs[i] = math.NaN(), math.NaN()
			continue
		}
		f := math.Max(0, math.Min(1, (t-pt[j])/(pt[j+1]-pt[j])))
		xs[i], zs[i] = px[j]+(px[j+1]-px[j])*f, pz[j]+(pz[j+1]-pz[j])*f
	}
	return xs, zs
}

// TelemetryBestLap returns the realistic best lap of the lap (fileID, n)'s session (all: of every
// session with its setup version) with the channels asked for, laid end to end like one lap, and
// with the track map when withMap.
func (l *Library) TelemetryBestLap(fileID int64, n int, all, video bool, names []string, withMap bool) (*BestLapView, *telemetry.LapData, error) {
	k, err := l.bestLap(fileID, n, all, video)
	if err != nil {
		return nil, nil, err
	}
	defer freeMemory()
	res, v := k.res, k.view
	d := &telemetry.LapData{FileID: fileID, N: n, LapMs: v.LapMs, DistHz: telemetry.BestHz, Channels: []telemetry.ChannelData{}}
	// the distance: metres along the track at every 1/BestHz of the realistic best lap
	piece := func(tau float64) int {
		i := 0
		for i+1 < len(v.Pieces) && v.Pieces[i+1].At <= tau {
			i++
		}
		return i
	}
	steps := int(res.Time*telemetry.BestHz) + 1
	d.Dist = make(telemetry.Floats, steps)
	for i := range d.Dist {
		tau := float64(i) / telemetry.BestHz
		p := v.Pieces[piece(tau)]
		s := evenAt64(res.S[p.Index], (p.T0+tau-p.At)*telemetry.BestHz)
		if i > 0 {
			s = math.Max(s, float64(d.Dist[i-1]))
		}
		d.Dist[i] = float32(math.Min(s, res.Length))
	}
	if len(names) > 0 {
		if err := l.bestChannels(k, d, names); err != nil {
			return nil, nil, err
		}
	}
	if withMap {
		d.Map = l.bestMap(k)
	}
	vv := *v // the kept view is shared
	vv.Reference = !video && l.isBestReference(fileID, n, all)
	if vv.Reference {
		l.db.SetKV(bestRefKV(fileID, n, all), strconv.Itoa(vv.LapMs)) // its lap time for the track page
	}
	return &vv, d, nil
}

func evenAt64(v []float64, f float64) float64 {
	n := len(v)
	if n == 0 {
		return 0
	}
	if f <= 0 {
		return v[0]
	}
	i := int(f)
	if i >= n-1 {
		return v[n-1]
	}
	return v[i] + (v[i+1]-v[i])*(f-float64(i))
}

// bestChannels lays the channels of the pieces end to end (each lap read once).
func (l *Library) bestChannels(k *bestKept, d *telemetry.LapData, names []string) error {
	v := k.view
	lapData := map[int]*telemetry.LapData{}
	for _, p := range k.res.Pieces {
		if lapData[p.Index] != nil {
			continue
		}
		r := k.pool[p.Index]
		ld, err := l.TelemetryLap(r.FileID, r.N, names, false)
		if err != nil {
			return err
		}
		lapData[p.Index] = ld
	}
	for _, name := range names {
		var out *telemetry.ChannelData
		for pi, p := range v.Pieces {
			ld := lapData[k.res.Pieces[pi].Index]
			var cd *telemetry.ChannelData
			for i := range ld.Channels {
				if ld.Channels[i].Name == name {
					cd = &ld.Channels[i]
				}
			}
			if cd == nil || len(cd.Data) == 0 {
				continue
			}
			if out == nil {
				out = &telemetry.ChannelData{ChannelInfo: cd.ChannelInfo}
			}
			last := pi == len(v.Pieces)-1
			for i, val := range cd.Data {
				t := float64(cd.T0) + float64(i)/float64(max(cd.Hz, 1))
				if len(cd.T) == len(cd.Data) {
					t = float64(cd.T[i])
				}
				if t < p.T0 || t > p.T1 || (t == p.T1 && !last) {
					continue
				}
				out.Data = append(out.Data, val)
				out.T = append(out.T, float32(p.At+t-p.T0))
			}
		}
		if out != nil {
			d.Channels = append(d.Channels, *out)
		}
	}
	return nil
}

// bestMap is the track map of the realistic best lap: the pieces' own car positions when every
// piece has them, else the reference lap's map, on the realistic best lap's distance.
func (l *Library) bestMap(k *bestKept) *telemetry.TrackMap {
	res := k.res
	r := k.pool[res.Ref]
	rd, err := l.TelemetryLap(r.FileID, r.N, nil, true)
	if err != nil || rd.Map == nil {
		return nil
	}
	ref := k.ins[res.Ref]
	allExact := true
	for _, p := range res.Pieces {
		allExact = allExact && res.Exact[p.Index] && k.ins[p.Index].X != nil
	}
	if rd.Map.Source == "position" && allExact {
		// the same turn of the game's axes as the reference's map (it may mirror one axis)
		sign := 1.0
		for i := range ref.Z {
			if !math.IsNaN(ref.Z[i]) && len(rd.Map.Y) > 0 {
				y0, z0 := float64(rd.Map.Y[0]), ref.Z[i] // both near the start of the lap
				if math.Abs(y0+z0) < math.Abs(y0-z0) {
					sign = -1
				}
				break
			}
		}
		m := &telemetry.TrackMap{Source: "position"}
		for _, p := range res.Pieces {
			in, s := k.ins[p.Index], res.S[p.Index]
			for i := int(math.Ceil(p.T0 * telemetry.BestHz)); i < len(in.X) && float64(i)/telemetry.BestHz <= p.T1; i++ {
				if math.IsNaN(in.X[i]) || math.IsNaN(in.Z[i]) {
					continue
				}
				m.X = append(m.X, float32(in.X[i]))
				m.Y = append(m.Y, float32(sign*in.Z[i]))
				m.Dist = append(m.Dist, float32(s[i]))
			}
		}
		if len(m.X) > 50 {
			return m
		}
	}
	// the reference lap's map, its distance moved onto the track coordinate
	m := *rd.Map
	m.Dist = make(telemetry.Floats, len(rd.Map.Dist))
	for i, dd := range rd.Map.Dist {
		m.Dist[i] = float32(interpUp(ref.Dist, res.S[res.Ref], float64(dd)))
	}
	return &m
}

// interpUp reads ys at x, xs going up (clamped).
func interpUp(xs, ys []float64, x float64) float64 {
	n := len(xs)
	if n == 0 {
		return x
	}
	if x <= xs[0] {
		return ys[0]
	}
	if x >= xs[n-1] {
		return ys[n-1]
	}
	lo, hi := 0, n-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if xs[mid] <= x {
			lo = mid
		} else {
			hi = mid
		}
	}
	span := xs[hi] - xs[lo]
	if span <= 0 {
		return ys[lo]
	}
	return ys[lo] + (ys[hi]-ys[lo])*(x-xs[lo])/span
}

// TelemetryBestLap3D returns the realistic best lap's path in its track's 3D scene: each piece's
// own line (the car position where the lap has it, else the track's typical line), its distance
// moved onto the track coordinate the best lap's channels use (D-314, phase 2).
func (l *Library) TelemetryBestLap3D(fileID int64, n int, all, video bool) (*LapPath3D, error) {
	k, err := l.bestLap(fileID, n, all, video)
	if err != nil {
		return nil, err
	}
	for try := 0; ; try++ {
		// the reference lap first: a lap with the car position may place the track anew
		r := k.pool[k.res.Ref]
		first, err := l.TelemetryLap3D(r.FileID, r.N)
		if err != nil {
			return nil, err
		}
		out, again := &LapPath3D{Exact: true, Scene: first.Scene}, false
		for _, p := range k.res.Pieces {
			r := k.pool[p.Index]
			lp, err := l.TelemetryLap3D(r.FileID, r.N)
			if err != nil {
				return nil, err
			}
			if lp.Scene != out.Scene {
				again = true // placed anew while reading: every piece again in the new placement
				break
			}
			out.Exact = out.Exact && lp.Exact
			in, s := k.ins[p.Index], k.res.S[p.Index]
			d0, d1 := evenAt64(in.Dist, p.T0*telemetry.BestHz), evenAt64(in.Dist, p.T1*telemetry.BestHz)
			for i := range lp.Dist {
				d := float64(lp.Dist[i])
				if d < d0 || d > d1 {
					continue
				}
				c := float32(interpUp(in.Dist, s, d))
				if m := len(out.Dist); m > 0 && c <= out.Dist[m-1] {
					continue // keep the distance going forward over a join
				}
				out.E, out.N, out.H = append(out.E, lp.E[i]), append(out.N, lp.N[i]), append(out.H, lp.H[i])
				out.Dist = append(out.Dist, c)
			}
		}
		if !again || try > 0 {
			return out, nil
		}
	}
}

// bestScope is how the store keeps a realistic best lap as the reference: 1 of its session, 2 of
// every session with its setup version.
func bestScope(all bool) int {
	if all {
		return 2
	}
	return 1
}

// bestRefKV is where the lap time of a realistic best lap made the reference is kept (the track
// page shows it without working the lap out).
func bestRefKV(fileID int64, n int, all bool) string {
	return fmt.Sprintf("tele-refbest/%d/%d/%d", fileID, n, bestScope(all))
}

// isBestReference says whether the realistic best lap of (fileID, n) is its car's reference: the
// one made the reference may have been opened from another lap of the same laps.
func (l *Library) isBestReference(fileID int64, n int, all bool) bool {
	f, err := l.db.TelemetryFile(fileID)
	if err != nil || f == nil {
		return false
	}
	rf, rn, best, ok, _ := l.db.TelemetryRef(f.Game, f.Car, f.Track)
	if !ok || best != bestScope(all) {
		return false
	}
	if rf == fileID && rn == n {
		return true
	}
	a, _, err1 := l.bestPool(fileID, n, all)
	b, _, err2 := l.bestPool(rf, rn, all)
	return err1 == nil && err2 == nil && bestKey(a, all) == bestKey(b, all)
}

// SetTelemetryBestReference makes the realistic best lap of (fileID, n) the reference lap of its car
// and track (D-314), or clears it. It must have been worked out (it is on the page that sets it).
func (l *Library) SetTelemetryBestReference(fileID int64, n int, all, on bool) error {
	if l.db == nil {
		return ErrNoHistory
	}
	if !on {
		f, err := l.db.TelemetryFile(fileID)
		if err != nil || f == nil {
			return history.ErrNotFound
		}
		// the reference may sit on another lap of the same laps
		if rf, rn, best, ok, _ := l.db.TelemetryRef(f.Game, f.Car, f.Track); ok && best > 0 && l.isBestReference(fileID, n, all) {
			fileID, n = rf, rn
		}
		if err := l.db.SetTelemetryBestReference(fileID, n, 0); err != nil {
			return err
		}
		l.publish(Event{Type: "telemetry"})
		return nil
	}
	k, err := l.bestLap(fileID, n, all, false)
	if err != nil {
		return err
	}
	err = l.db.SetTelemetryBestReference(fileID, n, bestScope(all))
	if errors.Is(err, store.ErrTeleNotFound) {
		return history.ErrNotFound
	}
	if err != nil {
		return err
	}
	l.db.SetKV(bestRefKV(fileID, n, all), strconv.Itoa(k.view.LapMs))
	l.publish(Event{Type: "telemetry"})
	return nil
}

// bestName is the scope of a realistic best lap kept as the reference, as the pages name it.
func bestName(best int) string {
	switch best {
	case 1:
		return "session"
	case 2:
		return "all"
	}
	return ""
}

// readyVideos returns the laps of the pool that have a finished recording (by recorded lap id).
func (l *Library) readyVideos(pool []store.TeleLapRow) map[int64]LapVideo {
	var ids []int64
	for _, r := range pool {
		if r.LapID != 0 {
			ids = append(ids, r.LapID)
		}
	}
	out := map[int64]LapVideo{}
	vs, err := l.LapVideos(ids)
	if err != nil {
		return out
	}
	for id, v := range vs {
		if v.Ready {
			out[id] = v
		}
	}
	return out
}
