package gamekit

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"setupman/internal/compare"
	"setupman/internal/game"
	"setupman/internal/setup"
)

// FileLayout describes a setups folder where every setup file lies exactly Depth folders deep and the game
// decides per file which car and track it is for: RaceRoom (<track>/<layout>/<car>_<name>.svm, D-282) and AMS2
// (one folder of files named by the game, D-283).
type FileLayout struct {
	Layout // Ext, Parse, Skip, SkipNames, Hint (Car and Track are not used)
	Depth  int
	// Place gives the car and track of one setup: dirs are its folders below the root (Depth of them), file
	// its name without extension. A car without ID is not a usable setup; why says what is wrong.
	Place func(dirs []string, file string, s *setup.Setup) (car game.Car, track game.Track, why string)
}

// Scan reads the folder (read-only, spec D-07), groups the setups per car and track and compares every pair
// within a track.
func (lay FileLayout) Scan(root string) (*game.Scan, error) {
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("cannot open folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	res := &game.Scan{Root: root, ScannedAt: time.Now(), Cars: []game.Car{}, Ignored: []game.Issue{}, Warnings: []game.Issue{}}
	ignore := func(rel, reason string) { res.Ignored = append(res.Ignored, game.Issue{RelPath: rel, Reason: reason}) }
	seen, nextID := 0, 0
	cars := map[string]*game.Car{}
	tracks := map[string]map[string]*game.Track{} // car → track id → track

	var walk func(dirs []string)
	walk = func(dirs []string) {
		dir := filepath.Join(append([]string{root}, dirs...)...)
		es, err := os.ReadDir(dir)
		if err != nil {
			if len(dirs) > 0 {
				ignore(strings.Join(dirs, "/"), "cannot read folder: "+err.Error())
			}
			return
		}
		for _, e := range es {
			relParts := append(append([]string{}, dirs...), e.Name())
			rel := strings.Join(relParts, "/")
			if len(dirs) < lay.Depth {
				if e.IsDir() {
					walk(relParts)
				} else {
					ignore(rel, "not in the folder the game reads")
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			switch {
			case e.IsDir():
				ignore(rel+"/", "subfolder (the game does not read subfolders)")
				continue
			case ext != lay.Ext:
				if why, ok := lay.Skip[ext]; ok {
					ignore(rel, why)
				} else {
					ignore(rel, "not a "+lay.Ext+" file")
				}
				continue
			}
			if why, ok := lay.SkipNames[strings.ToLower(e.Name())]; ok {
				ignore(rel, why)
				continue
			}
			seen++
			s, err := lay.read(filepath.Join(dir, e.Name()))
			if err != nil {
				ignore(rel, err.Error())
				continue
			}
			car, track, why := lay.Place(dirs, s.Name, s)
			if car.ID == "" {
				if why == "" {
					why = "the game's files don't say which car it is for"
				}
				ignore(rel, why)
				continue
			}
			if track.ID == "" {
				track.ID, track.Name = "any", "Any track"
			}
			s.ID = fmt.Sprintf("s%d", nextID)
			nextID++
			s.RelPath = rel
			if cars[car.ID] == nil {
				c := car
				cars[car.ID] = &c
				tracks[car.ID] = map[string]*game.Track{}
			}
			t := tracks[car.ID][track.ID]
			if t == nil {
				tt := track
				tt.Setups = nil
				t = &tt
				tracks[car.ID][track.ID] = t
			}
			t.Setups = append(t.Setups, *s)
		}
	}
	walk(nil)

	for id, c := range cars {
		for _, t := range tracks[id] {
			sort.Slice(t.Setups, func(i, j int) bool {
				return strings.ToLower(t.Setups[i].Name) < strings.ToLower(t.Setups[j].Name)
			})
			t.Pairs = compare.All(t.Setups)
			c.Tracks = append(c.Tracks, *t)
		}
		sort.Slice(c.Tracks, func(i, j int) bool { return c.Tracks[i].Name < c.Tracks[j].Name })
		res.Cars = append(res.Cars, *c)
	}
	sort.Slice(res.Cars, func(i, j int) bool { return res.Cars[i].Name+res.Cars[i].ID < res.Cars[j].Name+res.Cars[j].ID })
	if len(res.Cars) == 0 {
		if seen > 0 {
			res.Hint = "Found " + lay.Ext + " files but no usable setups. Check the ignored files."
		} else {
			res.Hint = lay.Hint
		}
	}
	return res, nil
}
