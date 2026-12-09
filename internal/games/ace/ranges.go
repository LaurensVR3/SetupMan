package ace

// What a car allows (D-250 to D-253). The setup file doesn't say it, and the game silently takes the closest value it
// allows. The limits of every car are built in (limits.json.gz, made from one build of the game). With another build
// installed they are pointed out and not enforced, so a game update never blocks a value. A newer file on this PC
// (LimitsFile) is used instead when it belongs to the installed build.

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"log"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"setupman/internal/games/gamekit"
)

// LimitsFile is the optional file ("" = none); set by main.
var LimitsFile string

// limit is what a car allows for one setting.
type limit struct {
	Min        float64   `json:"min"`
	Max        float64   `json:"max"`
	Step       float64   `json:"step"`
	Adjustable bool      `json:"adjustable"`
	Values     []float64 `json:"values,omitempty"` // only these, e.g. the steps of an anti-roll bar
}

// ok: a limit that says something.
func (l limit) ok() bool { return l.Adjustable && l.Max > l.Min }

// allows: x is inside the limits (and one of the values, when only some are possible).
func (l limit) allows(x float64) bool {
	tol := 1e-6 + math.Abs(x)*1e-5
	if len(l.Values) > 0 {
		for _, v := range l.Values {
			if math.Abs(v-x) <= tol {
				return true
			}
		}
		return false
	}
	return x >= l.Min-tol && x <= l.Max+tol
}

//go:embed limits.json.gz
var builtInFile []byte

type limitsDoc struct {
	Build string                      `json:"build"`
	Cars  map[string]map[string]limit `json:"cars"`
}

// builtIn are the limits SetupMan ships.
var builtIn = sync.OnceValue(func() (d limitsDoc) {
	gz, err := gzip.NewReader(bytes.NewReader(builtInFile))
	if err == nil {
		err = json.NewDecoder(gz).Decode(&d)
	}
	if err != nil {
		log.Printf("AC EVO limits: the built-in file can't be read: %v", err) // a test checks it
	}
	return
})

var limits struct {
	sync.Mutex
	file    string
	mod     time.Time
	checked time.Time
	cars    map[string]map[string]limit
	build   string // of the installed game
}

// steamBuild is the installed game's build; a variable for the tests.
var steamBuild = func() string { return gamekit.SteamBuild(SteamAppID) }

// fileLimits are the limits of the optional file, looked at again at most every 30 s.
func fileLimits() map[string]map[string]limit {
	l := &limits
	l.Lock()
	defer l.Unlock()
	if l.file == LimitsFile && time.Since(l.checked) < 30*time.Second {
		return l.cars
	}
	l.checked, l.build = time.Now(), steamBuild()
	if LimitsFile == "" {
		l.file, l.cars = "", nil
		return nil
	}
	st, err := os.Stat(LimitsFile)
	if err != nil {
		l.file, l.mod, l.cars = LimitsFile, time.Time{}, nil
		return nil
	}
	var f limitsDoc
	b, err := os.ReadFile(LimitsFile)
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	fresh := l.file != LimitsFile || !st.ModTime().Equal(l.mod)
	l.file, l.mod, l.cars = LimitsFile, st.ModTime(), nil
	now := l.build
	switch {
	case err != nil:
		if fresh {
			log.Printf("AC EVO limits: the file can't be read: %v", err)
		}
	case f.Build == "" || f.Build != now:
		if fresh {
			log.Printf("AC EVO limits: made for game build %s, installed is %s: the built-in ones are used", f.Build, now)
		}
	default:
		l.cars = f.Cars
		if fresh {
			log.Printf("AC EVO limits: %d cars, game build %s", len(f.Cars), f.Build)
		}
	}
	return l.cars
}

// carOf is the car's id in file value 9: "ks_mazda_mx5_nd_cup_preset_…" until 0.9, since 0.10 a path
// `content\cars\ks_mazda_mx5_nd_cup\presets\ks_mazda_mx5_nd_cup_preset_….carfinalstate` (D-319).
func carOf(preset string) string {
	if i := strings.LastIndexAny(preset, `\/`); i >= 0 {
		preset = preset[i+1:]
	}
	car, _, ok := strings.Cut(preset, "_preset")
	if !ok {
		return ""
	}
	return car
}

// limitOf is what the car of a setup allows for a value (ok false: not known). exact: for the installed game; else the
// limits are of another build, or the game isn't on this PC.
func limitOf(preset, path string) (l limit, exact, ok bool) {
	car := carOf(preset)
	if own := fileLimits(); own[car] != nil {
		l, ok = own[car][path]
		return l, true, ok
	}
	d := builtIn()
	l, ok = d.Cars[car][path]
	limits.Lock()
	defer limits.Unlock()
	return l, limits.build == d.Build, ok
}

func presetOf(vals []pbValue) string {
	for _, v := range vals {
		if v.path == "9" && !v.isNum {
			return v.text
		}
	}
	return ""
}
