package gamekit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"setupman/internal/game"
	"setupman/internal/setup"
)

func TestTreeLayoutScan(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("carA/baseline.sto")
	write("carA/Spa/quali.sto")
	write("carA/Season 1/Spa/race.sto")
	write("carA/Monza/race.sto")
	write("carA/notes.txt")
	write("carA/a/b/c/d/e/deep.sto")
	os.MkdirAll(filepath.Join(root, "carB"), 0o755)

	lay := TreeLayout{
		Layout: Layout{
			Ext:   ".sto",
			Parse: func([]byte) ([]setup.Field, error) { return nil, nil },
			Car:   func(f string) game.Car { return game.Car{Name: strings.ToUpper(f)} },
		},
		TrackOf: func(sub, name string) (string, string) {
			for _, part := range strings.Split(sub, "/") {
				if part == "Spa" || part == "Monza" {
					return strings.ToLower(part), part
				}
			}
			return "", "Any track"
		},
	}
	res, err := lay.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cars) != 1 || res.Cars[0].ID != "carA" {
		t.Fatalf("cars %+v", res.Cars)
	}
	got := map[string]game.Track{}
	for _, tr := range res.Cars[0].Tracks {
		got[tr.ID] = tr
	}
	if len(got["spa"].Setups) != 2 || got["spa"].Folder != "Season 1/Spa" && got["spa"].Folder != "Spa" {
		t.Fatalf("spa %+v", got["spa"])
	}
	if len(got["any"].Setups) != 1 || got["any"].Folder != "" || got["any"].Setups[0].RelPath != "carA/baseline.sto" {
		t.Fatalf("any %+v", got["any"])
	}
	if len(got["monza"].Setups) != 1 {
		t.Fatalf("monza %+v", got["monza"])
	}
	ignored := map[string]bool{}
	for _, i := range res.Ignored {
		ignored[i.RelPath] = true
	}
	if !ignored["carA/notes.txt"] || !ignored["carA/a/b/c/d/e/"] {
		t.Fatalf("ignored %+v", res.Ignored)
	}
}
