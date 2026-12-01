package acc

// The limits of ACC's settings in clicks (D-253). Published are: the tyre pressures of both compounds, the length of
// the caster and wheel rate tables (carunits.json), and everything of a few cars (limits.json, from Race Element; only
// the numbers). They are the community's numbers, so a value outside is pointed out and never refused.

import (
	_ "embed"
	"encoding/json"
	"math"
	"strings"
)

//go:embed limits.json
var limitsJSON []byte

// clickLimits: car → setting → front / rear / all → lowest and highest click.
var clickLimits = func() map[string]map[string]map[string][2]float64 {
	var doc struct {
		Cars map[string]map[string]map[string][2]float64 `json:"cars"`
	}
	if err := json.Unmarshal(limitsJSON, &doc); err != nil {
		panic("limits.json: " + err.Error()) // only possible if the embedded file is broken (a test checks it)
	}
	return doc.Cars
}()

// shortTable: published lists that setups saved by the game go beyond.
var shortTable = map[string]bool{"honda_nsx_gt3_evo/Caster": true}

const highestPressure = 35.0 // psi, both compounds

// applyLimits gives the fields of a setup the limits that are known for its car.
func applyLimits(s *Setup) {
	car := strings.ToLower(s.CarName)
	_, known := carUnits[car]
	for i := range s.Fields {
		f := &s.Fields[i]
		if f.Kind != "int" || f.Excluded {
			continue
		}
		leaf, idx := leafOf(f.Path)
		switch {
		case leaf == "tyrePressure" && known:
			f.Range = []float64{0, math.Round((highestPressure - f.Offset) / 0.1)}
		case len(f.Table) > 0:
			if len(f.Table) < 2 || shortTable[car+"/"+settingOf[leaf].setting] {
				continue
			}
			f.Range = []float64{0, float64(len(f.Table) - 1)}
		default:
			per := clickLimits[car][settingOf[leaf].setting]
			r, ok := per[position(leaf, idx)]
			if !ok {
				r, ok = per["all"]
			}
			if !ok || leaf == "rideHeight" && (idx == 1 || idx == 3) {
				continue
			}
			f.Range = []float64{r[0], r[1]}
		}
		f.RangeSoft = true
	}
}
