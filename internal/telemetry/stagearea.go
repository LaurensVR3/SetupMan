package telemetry

// Rally stage areas SetupMan ships (D-238): the roads around a stage (© OpenStreetMap contributors, ODbL) and where
// the game's coordinates lie on them. The coordinates are the same for every player and every variant of a
// stage in the area, so one driven stage places them all without asking a server. Made with
// Telemetry/claude-tools.local/stagearea.go.

import (
	"compress/gzip"
	"embed"
	"encoding/json"
	"path"
	"sync"
)

//go:embed stageareas/*.gz
var stageFiles embed.FS

// StageArea is one area with its placement.
type StageArea struct {
	Game string   `json:"game"`
	Name string   `json:"name"`
	Geo  GeoTrack `json:"geo"`
	Fit  GeoFit   `json:"fit"`
}

// StageAreas are the shipped areas of a game.
func StageAreas(game string) []StageArea {
	var out []StageArea
	for _, a := range allStageAreas() {
		if a.Game == game {
			out = append(out, a)
		}
	}
	return out
}

var allStageAreas = sync.OnceValue(func() (out []StageArea) {
	files, _ := stageFiles.ReadDir("stageareas")
	for _, e := range files {
		f, err := stageFiles.Open(path.Join("stageareas", e.Name()))
		if err != nil {
			continue
		}
		var a StageArea
		if gz, err := gzip.NewReader(f); err == nil && json.NewDecoder(gz).Decode(&a) == nil {
			out = append(out, a)
		}
		f.Close()
	}
	return
})
