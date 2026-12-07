package r3e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RaceRoom names cars, classes, tracks and layouts in r3e-data.json, which the game ships and updates itself
// (Game\GameData\General\r3e-data.json in its install folder). SetupMan only reads it.

type catCar struct {
	Name      string `json:"Name"`
	BrandName string `json:"BrandName"`
	ID        int    `json:"Id"`
	Class     int    `json:"Class"`
}

type catLayout struct {
	Name  string `json:"Name"`
	Track int    `json:"Track"`
	ID    int    `json:"Id"`
}

type catTrack struct {
	Name    string      `json:"Name"`
	ID      int         `json:"Id"`
	Layouts []catLayout `json:"layouts"`
}

type catClass struct {
	Name string `json:"Name"`
	ID   int    `json:"Id"`
}

type catalog struct {
	Cars    map[string]catCar   `json:"cars"`
	Tracks  map[string]catTrack `json:"tracks"`
	Classes map[string]catClass `json:"classes"`

	carSlugs []string          // every car slug, longest first
	bySlug   map[string]catCar // car slug → the first car with it
	layouts  map[string]layoutName
}

type layoutName struct{ track, layout string }

var reNotAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// slug writes a name as RaceRoom writes it in setup file names: lower case, every run of other characters one
// underscore ("Audi R8 LMS (2017)" → "audi_r8_lms_2017").
func slug(s string) string {
	return strings.Trim(reNotAlnum.ReplaceAllString(strings.ToLower(s), "_"), "_")
}

// trackID is SetupMan's id of a track layout: the track and layout as slugs ("spa_francorchamps.grand_prix").
func trackID(track, layout string) string {
	if layout == "" {
		return slug(track)
	}
	return slug(track) + "." + slug(layout)
}

func parseCatalog(b []byte) (*catalog, error) {
	var c catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c.bySlug, c.layouts = map[string]catCar{}, map[string]layoutName{}
	ids := make([]string, 0, len(c.Cars))
	for id := range c.Cars {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { a, _ := strconv.Atoi(ids[i]); b, _ := strconv.Atoi(ids[j]); return a < b })
	for _, id := range ids {
		car := c.Cars[id]
		s := slug(car.Name)
		if s == "" {
			continue
		}
		if _, ok := c.bySlug[s]; !ok {
			c.bySlug[s] = car
			c.carSlugs = append(c.carSlugs, s)
		}
	}
	sort.Slice(c.carSlugs, func(i, j int) bool { return len(c.carSlugs[i]) > len(c.carSlugs[j]) })
	for _, t := range c.Tracks {
		for _, l := range t.Layouts {
			c.layouts[trackID(t.Name, l.Name)] = layoutName{t.Name, l.Name}
		}
	}
	return &c, nil
}

// carOfFile splits a setup file name into the car slug and the setup name: the longest car slug the name starts
// with. "" = no known car.
func (c *catalog) carOfFile(file string) (car, name string) {
	s := slug(file)
	if c != nil {
		for _, cs := range c.carSlugs {
			if strings.HasPrefix(s, cs+"_") || s == cs {
				return cs, strings.TrimPrefix(strings.TrimPrefix(s, cs), "_")
			}
		}
	}
	return "", s
}

func (c *catalog) className(id int) string {
	if c == nil {
		return ""
	}
	return c.Classes[strconv.Itoa(id)].Name
}

// catalogCache reads r3e-data.json again when it changed (after a game update).
type catalogCache struct {
	mu    sync.Mutex
	path  string
	mod   time.Time
	cat   *catalog
	check time.Time
}

func (cc *catalogCache) get(find func() string) *catalog {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if time.Since(cc.check) < time.Minute && (cc.cat != nil || !cc.check.IsZero()) {
		return cc.cat
	}
	cc.check = time.Now()
	p := find()
	if p == "" {
		return cc.cat
	}
	st, err := os.Stat(p)
	if err != nil || (p == cc.path && st.ModTime().Equal(cc.mod)) {
		return cc.cat
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return cc.cat
	}
	if c, err := parseCatalog(b); err == nil {
		cc.cat, cc.path, cc.mod = c, p, st.ModTime()
	}
	return cc.cat
}

// catalogIn is where the catalog lies in an install folder.
func catalogIn(install string) string {
	return filepath.Join(install, "Game", "GameData", "General", "r3e-data.json")
}
