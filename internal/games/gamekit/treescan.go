package gamekit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"setupman/internal/compare"
	"setupman/internal/game"
)

// TreeLayout describes a setups folder laid out as <root>/<car>/<any subfolders>/<setup file>: the game lists
// every setup file of the car, also in subfolders the user made (iRacing, D-281). The track of a setup is
// worked out from its subfolders and name; setups of one track may lie in several folders.
type TreeLayout struct {
	Layout // Ext, Parse, Car, Skip, SkipNames, Hint (Track is not used)
	// TrackOf gives the track of a setup from the subfolders inside the car folder ("a/b", "" = none) and the
	// file name without extension. id is lower case; "" is not allowed.
	TrackOf func(sub, file string) (id, name string)
	// MaxDepth: subfolders deeper than this are not read (0 = 4).
	MaxDepth int
}

// Scan reads the folder (read-only, spec D-07), groups the setups per car and track and compares every
// pair within a track.
func (lay TreeLayout) Scan(root string) (*game.Scan, error) {
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("cannot open folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	depth := lay.MaxDepth
	if depth <= 0 {
		depth = 4
	}
	res := &game.Scan{Root: root, ScannedAt: time.Now(), Cars: []game.Car{}, Ignored: []game.Issue{}, Warnings: []game.Issue{}}
	ignore := func(rel, reason string) { res.Ignored = append(res.Ignored, game.Issue{RelPath: rel, Reason: reason}) }
	seen, nextID := 0, 0

	carDirs, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("cannot read folder: %w", err)
	}
	for _, carDir := range carDirs {
		if !carDir.IsDir() {
			ignore(carDir.Name(), "not inside a car folder")
			continue
		}
		carRoot := filepath.Join(root, carDir.Name())
		tracks := map[string]*game.Track{}
		folders := map[string]map[string]int{} // track id → folder → setups in it (the most common one is kept)
		_ = filepath.WalkDir(carRoot, func(path string, d fs.DirEntry, err error) error {
			relCar, _ := filepath.Rel(carRoot, path)
			relCar = filepath.ToSlash(relCar)
			rel := carDir.Name() + "/" + relCar
			if err != nil {
				if path != carRoot {
					ignore(rel, "cannot read: "+err.Error())
				}
				return nil
			}
			if d.IsDir() {
				if path != carRoot && strings.Count(relCar, "/")+1 > depth {
					ignore(rel+"/", "too many folders deep")
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != lay.Ext {
				if why, ok := lay.Skip[ext]; ok {
					if why != "" { // "" = a file of the game's that belongs there: not listed
						ignore(rel, why)
					}
				} else {
					ignore(rel, "not a "+lay.Ext+" file")
				}
				return nil
			}
			if why, ok := lay.SkipNames[strings.ToLower(d.Name())]; ok {
				ignore(rel, why)
				return nil
			}
			seen++
			s, err := lay.read(path)
			if err != nil {
				ignore(rel, err.Error())
				return nil
			}
			s.ID = fmt.Sprintf("s%d", nextID)
			nextID++
			s.RelPath = rel
			sub := ""
			if i := strings.LastIndex(relCar, "/"); i >= 0 {
				sub = relCar[:i]
			}
			id, name := lay.TrackOf(sub, s.Name)
			if id == "" {
				id = "any"
			}
			t := tracks[id]
			if t == nil {
				t = &game.Track{ID: id, Name: name}
				tracks[id] = t
				folders[id] = map[string]int{}
			}
			folders[id][sub]++
			t.Setups = append(t.Setups, *s)
			return nil
		})
		if len(tracks) == 0 {
			continue // empty car folders are normal (the game creates them)
		}
		car := lay.Car(carDir.Name())
		car.ID = carDir.Name()
		for id, t := range tracks {
			best, n := "", -1
			for f, c := range folders[id] {
				if c > n || (c == n && f < best) {
					best, n = f, c
				}
			}
			t.Folder = best
			sort.Slice(t.Setups, func(i, j int) bool {
				return strings.ToLower(t.Setups[i].Name) < strings.ToLower(t.Setups[j].Name)
			})
			t.Pairs = compare.All(t.Setups)
			car.Tracks = append(car.Tracks, *t)
		}
		sort.Slice(car.Tracks, func(i, j int) bool { return car.Tracks[i].Name < car.Tracks[j].Name })
		res.Cars = append(res.Cars, car)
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
