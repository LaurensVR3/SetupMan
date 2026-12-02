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

// TrackLayout describes a setups folder laid out as <root>/<track>/<setup file>, with the car named inside
// each file (Le Mans Ultimate, D-263).
type TrackLayout struct {
	Layout                                   // Ext, Parse, Car (by the car's id), Track, Skip, SkipNames, Hint
	CarOf  func(fields []setup.Field) string // the car's id as the file names it ("" = not a usable setup)
}

// Scan reads the folder (read-only, spec D-07), groups the setups per car and track and compares every
// pair within a track.
func (lay TrackLayout) Scan(root string) (*game.Scan, error) {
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

	trackDirs, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("cannot read folder: %w", err)
	}
	cars := map[string]*game.Car{}
	tracks := map[string]map[string]*game.Track{} // car → lower-case track folder → track
	for _, trackDir := range trackDirs {
		if !trackDir.IsDir() {
			ignore(trackDir.Name(), "not inside a track folder")
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, trackDir.Name()))
		if err != nil {
			ignore(trackDir.Name(), "cannot read folder: "+err.Error())
			continue
		}
		for _, f := range files {
			rel := trackDir.Name() + "/" + f.Name()
			ext := strings.ToLower(filepath.Ext(f.Name()))
			switch {
			case f.IsDir():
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
			if why, ok := lay.SkipNames[strings.ToLower(f.Name())]; ok {
				ignore(rel, why)
				continue
			}
			seen++
			s, err := lay.read(filepath.Join(root, trackDir.Name(), f.Name()))
			if err != nil {
				ignore(rel, err.Error())
				continue
			}
			carID := lay.CarOf(s.Fields)
			if carID == "" {
				ignore(rel, "the file doesn't say which car it is for")
				continue
			}
			s.ID = fmt.Sprintf("s%d", nextID)
			nextID++
			s.RelPath = rel
			if cars[carID] == nil {
				c := lay.Car(carID)
				c.ID = carID
				cars[carID] = &c
				tracks[carID] = map[string]*game.Track{}
			}
			tid := strings.ToLower(trackDir.Name())
			t := tracks[carID][tid]
			if t == nil {
				t = &game.Track{ID: tid, Name: lay.Track(trackDir.Name()), Folder: trackDir.Name()}
				tracks[carID][tid] = t
			}
			t.Setups = append(t.Setups, *s)
		}
	}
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
