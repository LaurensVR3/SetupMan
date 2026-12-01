package ace

// What a car allows (D-250, D-252). The setup file doesn't say it, and the game silently takes the closest value it
// allows. Known are a few values seen in the game, and whatever an optional file on this PC says (LimitsFile);
// SetupMan neither ships nor makes that file. It belongs to one build of the game: after a game update it is
// ignored, so old limits never block a value.

import (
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

// seen: the MX-5's camber, from the owner; equal to where the sliders stand on their screenshots.
var seen = map[string]map[string]limit{
	"ks_mazda_mx5_nd_cup": {"4{w}.2": {Min: -3.8, Max: -1, Step: 0.1, Adjustable: true}},
}

var limits struct {
	sync.Mutex
	file    string
	mod     time.Time
	checked time.Time
	cars    map[string]map[string]limit
}

// steamBuild is the installed game's build; a variable for the tests.
var steamBuild = func() string { return gamekit.SteamBuild(SteamAppID) }

// fileLimits are the limits of the optional file, looked at again at most every 30 s.
func fileLimits() map[string]map[string]limit {
	l := &limits
	l.Lock()
	defer l.Unlock()
	if LimitsFile == "" {
		return nil
	}
	if l.file == LimitsFile && time.Since(l.checked) < 30*time.Second {
		return l.cars
	}
	l.checked = time.Now()
	st, err := os.Stat(LimitsFile)
	if err != nil {
		l.file, l.mod, l.cars = LimitsFile, time.Time{}, nil
		return nil
	}
	var f struct {
		Build string                      `json:"build"`
		Cars  map[string]map[string]limit `json:"cars"`
	}
	b, err := os.ReadFile(LimitsFile)
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	fresh := l.file != LimitsFile || !st.ModTime().Equal(l.mod)
	l.file, l.mod, l.cars = LimitsFile, st.ModTime(), nil
	now := steamBuild()
	switch {
	case err != nil:
		if fresh {
			log.Printf("AC EVO limits: the file can't be read: %v", err)
		}
	case f.Build == "" || f.Build != now:
		if fresh {
			log.Printf("AC EVO limits: made for game build %s, installed is %s: not used", f.Build, now)
		}
	default:
		l.cars = f.Cars
		if fresh {
			log.Printf("AC EVO limits: %d cars, game build %s", len(f.Cars), f.Build)
		}
	}
	return l.cars
}

// carOf is the car's id in file value 9 ("ks_mazda_mx5_nd_cup_preset_…").
func carOf(preset string) string {
	car, _, ok := strings.Cut(preset, "_preset")
	if !ok {
		return ""
	}
	return car
}

// limitOf is what the car of a setup allows for a value (ok false: not known).
func limitOf(preset, path string) (limit, bool) {
	car := carOf(preset)
	if cars := fileLimits(); cars[car] != nil {
		l, ok := cars[car][path]
		return l, ok
	}
	if m := reWheel.FindStringSubmatch(path); m != nil {
		path = m[1] + "{w}." + m[3]
	}
	l, ok := seen[car][path]
	return l, ok
}

func presetOf(vals []pbValue) string {
	for _, v := range vals {
		if v.path == "9" && !v.isNum {
			return v.text
		}
	}
	return ""
}
