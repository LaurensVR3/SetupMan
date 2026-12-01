package acr

// What each car allows (D-255): minimum, maximum and step of every setting, from the game's own setup files
// (limits.json, one build of the game; only the numbers). The presets that come with the game go beyond them in a few
// cars, and where the game leaves a maximum out, its default counts here: so a value outside is pointed out and never refused.

import (
	_ "embed"
	"encoding/json"

	"setupman/internal/setup"
)

//go:embed limits.json
var limitsJSON []byte

// limits: car → setting → minimum, maximum, step.
var limits = func() map[string]map[string][3]float64 {
	var doc struct {
		Cars map[string]map[string][3]float64 `json:"cars"`
	}
	if err := json.Unmarshal(limitsJSON, &doc); err != nil {
		panic("limits.json: " + err.Error()) // only possible if the embedded file is broken (a test checks it)
	}
	return doc.Cars
}()

// applyLimits gives the fields of a setup the limits of its car, and the game's own step.
func applyLimits(car string, fs []setup.Field) {
	for i := range fs {
		f := &fs[i]
		l, ok := limits[car][f.Path]
		if !ok || f.Kind != "int" && f.Kind != "float" {
			continue
		}
		f.Range, f.RangeSoft = []float64{l[0], l[1]}, true
		if f.EditStep > 0 && l[2] > 0 {
			f.EditStep = l[2]
		}
	}
}
