package library

// 3D telemetry (spec D-190): a track's scene (where the game's track lies on the real world, the
// terrain, the track's typical line) and each lap's path in it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"setupman/internal/history"
	"setupman/internal/maps3d"
	"setupman/internal/store"
	"setupman/internal/telemetry"
)

// ErrNo3D: SetupMan has no real-world data for this track.
var ErrNo3D = errors.New("no 3D map data for this track yet")

const scene3DVersion = 4

// Path3D is a line in the scene: metres east, north and up, with the distance along the lap.
type Path3D struct {
	E    telemetry.Floats `json:"e"`
	N    telemetry.Floats `json:"n"`
	H    telemetry.Floats `json:"h"`
	Dist telemetry.Floats `json:"dist"`
}

// Scene3D is what the 3D view needs of a track.
type Scene3D struct {
	Track     string          `json:"track"`
	Lat       float64         `json:"lat"` // origin of E, N
	Lon       float64         `json:"lon"`
	Source    string          `json:"source"` // how the track was placed: "position" (the game's car position) or "calculated"
	Line      Path3D          `json:"line"`   // the track's typical line (a lap of the fit)
	Terrain   *maps3d.Terrain `json:"terrain,omitempty"`
	NoTerrain string          `json:"noTerrain,omitempty"` // why there is no terrain (offline)
	Photos    maps3d.Photos   `json:"photos"`
	Credits   []string        `json:"credits"`
	From      string          `json:"from,omitempty"` // how a track without a map of its own was found; its location can be changed
	// Approx: placed as well as possible, the lap doesn't lie on the real track (D-330): the view warns
	Approx *GeoApprox `json:"approx,omitempty"`

	fit     telemetry.GeoFit
	hOffset float64   // game height + hOffset = metres above sea level (position source)
	built   time.Time // when the scene was made: without terrain, the download is tried again after a minute
}

// kept3D is the fit stored in the library (KV), so it is worked out once per track.
type kept3D struct {
	V      int              `json:"v"`
	Source string           `json:"source"`
	Fit    telemetry.GeoFit `json:"fit"`
	FileID int64            `json:"fileId"`
	Lap    int              `json:"lap"`
	// the lap's line: E, N (fitted), the game's height (position source) and the distance
	E, N, Y, Dist []float32
}

type scene3DCache struct {
	mu       sync.Mutex
	scenes   map[string]*Scene3D
	checked  map[string]bool   // a calculated fit: looked for an extra-log lap this run
	failed   map[string]bool   // laps ("file/lap") whose car positions could not place the track: not tried again this run
	notFound map[string]string // tracks looked up without a result this run, with the message
	busy     sync.Mutex        // one fit at a time (a fit takes a few seconds)
}

// terrainRetry is how long a scene without terrain (offline) is kept before the download is tried again.
const terrainRetry = time.Minute

// Track3D returns the scene of a track, fitting the track and downloading the terrain the first time.
func (l *Library) Track3D(gameID, track string) (*Scene3D, error) {
	if l.db == nil {
		return nil, ErrNoHistory
	}
	track = strings.ToLower(track)
	g, mkey, from, ok := l.GeoOf(gameID, track)
	if !ok {
		if err := l.findGeo(gameID, track); err != nil {
			return nil, err
		}
		if g, mkey, from, ok = l.GeoOf(gameID, track); !ok {
			return nil, ErrNo3D
		}
	}
	c := &l.scene3D
	key := gameID + "/" + track
	c.mu.Lock()
	if c.scenes == nil {
		c.scenes, c.checked, c.failed = map[string]*Scene3D{}, map[string]bool{}, map[string]bool{}
	}
	s := c.scenes[key]
	c.mu.Unlock()
	if s == nil || (s.Terrain == nil && s.NoTerrain != "" && time.Since(s.built) > terrainRetry) {
		var err error
		if s, err = l.buildScene3D(gameID, track, mkey, g); err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.scenes[key] = s
		c.mu.Unlock()
	}
	out := *s
	out.From = from
	out.Approx = l.keptGeoOf(gameID, track).Approx
	if l.Maps != nil {
		out.Photos = l.Maps.PhotoStatus(mkey, g) // the view adds the photo's credit while it shows the photo
	}
	return &out, nil
}

func (l *Library) buildScene3D(gameID, track, mkey string, g telemetry.GeoTrack) (*Scene3D, error) {
	c := &l.scene3D
	c.busy.Lock()
	defer c.busy.Unlock()
	kv := "tele-3d/" + gameID + "/" + track
	var k kept3D
	if v, _ := l.db.GetKV(kv); v != "" && json.Unmarshal([]byte(v), &k) == nil && k.V == scene3DVersion {
		c.mu.Lock()
		look := k.Source != "position" && !c.checked[kv]
		c.checked[kv] = true
		c.mu.Unlock()
		if look {
			if nk, ok := l.fitTrack(gameID, track, g, true); ok {
				k = nk
				l.saveKept3D(kv, k)
			}
		}
	} else {
		var ok bool
		if k, ok = l.fitTrack(gameID, track, g, false); !ok {
			return nil, &NotPlacedError{"SetupMan could not place this track on the map: no lap with a usable line."}
		}
		l.saveKept3D(kv, k)
	}
	s := &Scene3D{Track: track, Lat: g.Lat, Lon: g.Lon, Source: k.Source, fit: k.Fit, built: time.Now(),
		Credits: []string{"Track lines © OpenStreetMap contributors (ODbL)"}}
	if l.roadFit(gameID, track) != nil {
		s.Credits = append(s.Credits, maps3d.TilesCredit)
	}
	if l.Maps != nil {
		t, err := l.Maps.Terrain(mkey, g)
		if err != nil {
			log.Printf("3D terrain %s: %v", track, err)
			s.NoTerrain = "The terrain could not be downloaded. Check the internet connection; once downloaded, it is kept on this PC."
		} else {
			s.Terrain = t
			s.Credits = append(s.Credits, maps3d.TerrainCredit)
		}
	}
	// heights of the line
	s.Line = Path3D{E: k.E, N: k.N, Dist: k.Dist, H: make(telemetry.Floats, len(k.E))}
	if k.Source == "position" {
		var d []float64
		for i := range k.E {
			if s.Terrain != nil {
				d = append(d, s.Terrain.At(float64(k.E[i]), float64(k.N[i]))-float64(k.Y[i]))
			} else {
				d = append(d, -float64(k.Y[i]))
			}
		}
		s.hOffset = median(d)
		for i := range k.Y {
			s.Line.H[i] = float32(float64(k.Y[i]) + s.hOffset)
		}
	} else if s.Terrain != nil {
		for i := range k.E {
			s.Line.H[i] = float32(s.Terrain.At(float64(k.E[i]), float64(k.N[i])))
		}
	}
	if s.Terrain != nil && k.Source == "position" {
		t := *s.Terrain
		t.H = flattenAlong(s.Terrain, s.Line)
		s.Terrain = &t
	}
	return s, nil
}

func (l *Library) saveKept3D(kv string, k kept3D) {
	if b, err := json.Marshal(k); err == nil {
		l.db.SetKV(kv, string(b))
	}
}

// fitTrack places the track on the real world: from the game's car position in a lap with the extra
// log when there is one (fastest first), else from the fastest lap's calculated line. onlyPosition:
// only try the car position.
func (l *Library) fitTrack(gameID, track string, g telemetry.GeoTrack, onlyPosition bool) (kept3D, bool) {
	rows, err := l.db.TelemetryTrackLaps(gameID, "", track)
	if err != nil || len(rows) == 0 {
		return kept3D{}, false
	}
	for _, r := range rows[:min(len(rows), 40)] {
		if p := l.lapPositions(r.FileID, r.N); p != nil {
			if k, ok := fitFromPositions(track, g, p, r.FileID, r.N, l.roadFit(gameID, track), l.geoModeOf(gameID, track)); ok {
				return k, true
			}
		}
	}
	if onlyPosition || l.roadFit(gameID, track) != nil {
		return kept3D{}, false
	}
	// the calculated line: the size is right (speed integrated), so only turned and shifted (unless the track
	// lies on its map a little larger or smaller, D-330); a lap whose line doesn't cover the whole lap (ACC kept no
	// data for part of it) is skipped
	mode := l.geoModeOf(gameID, track)
	tried := 0
	for _, r := range rows {
		if tried == 5 {
			break
		}
		if r.DistM < 1000 {
			continue
		}
		m := l.lapMap(r.FileID, r.N)
		if m == nil || len(m.X) < 50 || m.Dist[len(m.Dist)-1] < float32(r.DistM*0.95) {
			continue
		}
		tried++
		xs, zs := make([]float64, len(m.X)), make([]float64, len(m.X))
		length := 0.0
		for i := range m.X {
			xs[i], zs[i] = float64(m.X[i]), float64(m.Y[i])
			if i > 0 {
				length += math.Hypot(xs[i]-xs[i-1], zs[i]-zs[i-1])
			}
		}
		if length < r.DistM*0.9 {
			continue
		}
		f, _ := telemetry.FitToGeo(g, xs, zs, mode.scaled)
		log.Printf("3D: %s placed from the calculated line of a lap (file %d lap %d, %.0f m): %.1f m", track, r.FileID, r.N, length, f.RMS)
		ln := geoLine{xs, zs, false}
		if mode.approx { // as well as possible (D-330)
			if math.IsInf(f.RMS, 1) || f.Points == 0 || !shapeOK(f, ln) {
				continue
			}
		} else if _, own := telemetry.Geo(track); f.RMS > 15 || (mode.scaled && math.Abs(f.Scale-1) > geoScaleMax) || (!own && !liesOn(g, f, ln)) {
			continue
		}
		k := kept3D{V: scene3DVersion, Source: "calculated", Fit: f, FileID: r.FileID, Lap: r.N, Dist: m.Dist, Y: make([]float32, len(m.X))}
		for i := range m.X {
			e, n := f.Apply(xs[i], zs[i])
			k.E, k.N = append(k.E, float32(e)), append(k.N, float32(n))
		}
		return k, true
	}
	return kept3D{}, false
}

// geoMode is how a found track lies on its map (D-330): a little larger or smaller (scaled), or only as well as
// possible (approx).
type geoMode struct{ scaled, approx bool }

func (l *Library) geoModeOf(gameID, track string) geoMode {
	k := l.keptGeoOf(gameID, strings.ToLower(track))
	return geoMode{k.Scaled, k.Approx != nil}
}

// fitFromPositions places the track from one lap's car positions.
// fit: the track's placement on ordinary roads, kept when it was found (D-238); nil = fit this lap.
func fitFromPositions(track string, g telemetry.GeoTrack, p *lapPos, fileID int64, n int, fit *telemetry.GeoFit, mode geoMode) (kept3D, bool) {
	xs, zs := make([]float64, len(p.x)), make([]float64, len(p.x))
	for i := range p.x {
		xs[i], zs[i] = float64(p.x[i]), float64(p.z[i])
	}
	var f telemetry.GeoFit
	ok := false
	if fit != nil {
		f, ok = *fit, g.Coverage(*fit, xs, zs, geoLimit) >= roadCoverage
	} else {
		f, ok = telemetry.FitToGeo(g, xs, zs, mode.scaled)
		if mode.scaled && math.Abs(f.Scale-1) > geoScaleMax {
			ok = false
		}
	}
	ln := geoLine{xs, zs, true}
	if mode.approx && fit == nil { // as well as possible (D-330): the game's own positions, rigidly placed
		ok = !math.IsInf(f.RMS, 1) && f.Points > 0 && shapeOK(f, ln)
	}
	log.Printf("3D: %s placed from the car position of a lap (file %d lap %d): %.1f m, ok %v", track, fileID, n, f.RMS, ok)
	if _, own := telemetry.Geo(track); !ok || (fit == nil && !own && !mode.approx && !liesOn(g, f, ln)) {
		return kept3D{}, false
	}
	k := kept3D{V: scene3DVersion, Source: "position", Fit: f, FileID: fileID, Lap: n, Y: p.y, Dist: p.dist}
	for i := range p.x {
		e, nn := f.Apply(xs[i], zs[i])
		k.E, k.N = append(k.E, float32(e)), append(k.N, float32(nn))
	}
	return k, true
}

// lapPos is a lap's car positions from the extra log, in the game's coordinates, with the distance
// along the lap (metres, from the MoTeC speed: the same distance the graphs use).
type lapPos struct {
	x, y, z, dist []float32
}

func (l *Library) lapPositions(fileID int64, n int) *lapPos {
	f, err := l.db.TelemetryFile(fileID)
	if err != nil || f == nil {
		return nil
	}
	laps, err := l.db.TelemetryLaps(fileID)
	if err != nil {
		return nil
	}
	i := lapIndex(laps, n)
	if i < 0 || !laps[i].Complete {
		return nil
	}
	lap := &laps[i]
	extra := l.extraLog(f.Game, lapExtraSession(laps, i, f.SessionID))
	if extra == nil {
		return nil
	}
	xlap, ok := extra.FindLap(lap.LapMs)
	if !ok {
		return nil
	}
	xi, yi, zi, ti := extra.Index(telemetry.ExtraPosX), extra.Index("POS_Y"), extra.Index(telemetry.ExtraPosZ), extra.Index(telemetry.ExtraLapTime)
	if xi < 0 || yi < 0 || zi < 0 || ti < 0 {
		return nil
	}
	lf, err := l.teleOpen(f)
	if err != nil {
		return nil
	}
	d, err := telemetry.ReadLap(lf, *lap, nil, extra, &xlap) // of a stage: the distance along the stage (D-244)
	lf.Close()
	if err != nil || len(d.Dist) < 2 {
		return nil
	}
	dist := func(t float64) float32 {
		i := (t - d.DistT0) * float64(d.DistHz)
		j := min(max(int(i), 0), len(d.Dist)-1)
		return d.Dist[j]
	}
	p := &lapPos{}
	back := telemetry.GoingBack(extra, xlap)
	for r := xlap.From; r < xlap.To; r++ {
		x, z := extra.Data[xi][r], extra.Data[zi][r]
		if x == 0 && z == 0 || back[r] {
			continue
		}
		d := dist(float64(extra.Data[ti][r]) / 1000)
		if n := len(p.dist); n > 0 && d < p.dist[n-1] {
			continue // a row where the lap clock already restarted (the next lap's first reading)
		}
		p.x, p.y, p.z = append(p.x, x), append(p.y, extra.Data[yi][r]), append(p.z, z)
		p.dist = append(p.dist, d)
	}
	if len(p.x) < 50 {
		return nil
	}
	return p
}

func (l *Library) teleLapOf(fileID int64, n int) *store.TeleLap {
	laps, err := l.db.TelemetryLaps(fileID)
	if err != nil {
		return nil
	}
	if i := lapIndex(laps, n); i >= 0 {
		return &laps[i]
	}
	return nil
}

// LapPath3D is one lap's line in its track's scene. Exact: from the car's recorded position; else
// the track's typical line stretched to the lap's length ("approximate position", Q-TL19).
type LapPath3D struct {
	Path3D
	Exact bool   `json:"exact"`
	Scene string `json:"scene"` // the scene's placement this path belongs to; the view reloads the scene when it differs
}

// TelemetryLap3D returns a lap's path in its track's scene.
func (l *Library) TelemetryLap3D(fileID int64, n int) (*LapPath3D, error) {
	if l.db == nil {
		return nil, ErrNoHistory
	}
	f, err := l.db.TelemetryFile(fileID)
	if err != nil {
		return nil, err
	}
	lap := l.teleLapOf(fileID, n)
	if f == nil || lap == nil {
		return nil, history.ErrNotFound
	}
	s, err := l.Track3D(f.Game, f.Track)
	if err != nil {
		return nil, err
	}
	p := l.lapPositions(fileID, n)
	tried := fmt.Sprintf("%d/%d", fileID, n)
	l.scene3D.mu.Lock()
	failed := l.scene3D.failed[tried]
	l.scene3D.mu.Unlock()
	if p != nil && s.Source != "position" && !failed {
		// the first lap with the car position at this track (e.g. driven since SetupMan started):
		// place the track from it now, so this lap and the next are exact. A lap that can't place it
		// is remembered, so the fit (a few seconds) isn't redone each time the lap is opened.
		if g, _, _, ok := l.GeoOf(f.Game, f.Track); ok {
			k, ok := fitFromPositions(strings.ToLower(f.Track), g, p, fileID, n, l.roadFit(f.Game, f.Track), l.geoModeOf(f.Game, f.Track))
			if !ok {
				l.scene3D.mu.Lock()
				l.scene3D.failed[tried] = true
				l.scene3D.mu.Unlock()
			} else {
				l.saveKept3D("tele-3d/"+f.Game+"/"+strings.ToLower(f.Track), k)
				l.scene3D.mu.Lock()
				delete(l.scene3D.scenes, f.Game+"/"+strings.ToLower(f.Track))
				l.scene3D.mu.Unlock()
				if s, err = l.Track3D(f.Game, f.Track); err != nil {
					return nil, err
				}
			}
		}
	}
	if s.Source == "position" {
		if p != nil {
			out := &LapPath3D{Exact: true, Scene: s.Source, Path3D: Path3D{Dist: p.dist}}
			for i := range p.x {
				e, nn := s.fit.Apply(float64(p.x[i]), float64(p.z[i]))
				out.E, out.N = append(out.E, float32(e)), append(out.N, float32(nn))
				out.H = append(out.H, float32(float64(p.y[i])+s.hOffset))
			}
			return out, nil
		}
	}
	out := &LapPath3D{Scene: s.Source, Path3D: Path3D{E: s.Line.E, N: s.Line.N, H: s.Line.H, Dist: make(telemetry.Floats, len(s.Line.Dist))}}
	k := 1.0
	if total := s.Line.Dist[len(s.Line.Dist)-1]; total > 0 && lap.DistM > 100 {
		k = lap.DistM / float64(total)
	}
	for i, d := range s.Line.Dist {
		out.Dist[i] = float32(float64(d) * k)
	}
	return out, nil
}

// flattenAlong pulls the terrain to the track's height near its line (the open terrain data is
// coarse; the game's track height is exact): fully within 12 m, fading out by 40 m.
func flattenAlong(t *maps3d.Terrain, line Path3D) telemetry.Floats {
	out := append(telemetry.Floats{}, t.H...)
	// line points by cell for a quick nearest search
	const cell = 20.0
	grid := map[[2]int][]int{}
	for i := range line.E {
		k := [2]int{int(math.Floor(float64(line.E[i]) / cell)), int(math.Floor(float64(line.N[i]) / cell))}
		grid[k] = append(grid[k], i)
	}
	for r := 0; r < t.Rows; r++ {
		for c := 0; c < t.Cols; c++ {
			e, n := t.E0+float64(c)*t.Step, t.N0+float64(r)*t.Step
			k := [2]int{int(math.Floor(e / cell)), int(math.Floor(n / cell))}
			best, bh := 1e9, 0.0
			for a := k[0] - 2; a <= k[0]+2; a++ {
				for b := k[1] - 2; b <= k[1]+2; b++ {
					for _, i := range grid[[2]int{a, b}] {
						if d := math.Hypot(float64(line.E[i])-e, float64(line.N[i])-n); d < best {
							best, bh = d, float64(line.H[i])
						}
					}
				}
			}
			if best >= 40 {
				continue
			}
			w := math.Min(1, (40-best)/28)
			h := float64(out[r*t.Cols+c])
			out[r*t.Cols+c] = float32(h + (bh-0.4-h)*w) // 0.4 m below the line: the line is drawn on top
		}
	}
	return out
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64{}, v...)
	sort.Float64s(s)
	return s[len(s)/2]
}
