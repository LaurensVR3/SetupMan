package acc

import (
	"testing"

	"setupman/internal/setup"
)

func intField(path string) setup.Field {
	return setup.Field{Path: path, Kind: "int", Value: "5", Num: 5}
}

func TestPublishedLimits(t *testing.T) {
	for car, sets := range clickLimits {
		if _, ok := carUnits[car]; !ok {
			t.Error("no such car:", car)
		}
		for s, per := range sets {
			for pos, r := range per {
				if r[0] < 0 || r[1] <= r[0] || pos != "front" && pos != "rear" && pos != "all" {
					t.Error(car, s, pos, r)
				}
			}
		}
	}
	// Porsche 992 GT3 R: camber -4 to -1.5 in steps of 0.1 is 25 clicks; every limit only points out
	s := &Setup{CarName: "porsche_992_gt3_r"}
	s.Fields = append(s.Fields, intField("basicSetup.alignment.camber[0]"), intField("basicSetup.tyres.tyrePressure[0]"), intField("basicSetup.alignment.casterLF"), intField("advancedSetup.dampers.bumpSlow[0]"))
	applyCarUnits(s)
	s.Fields[1].Offset = 20.3
	applyLimits(s)
	for i, hi := range []float64{25, 147, float64(len(s.Fields[2].Table) - 1), 17} {
		f := s.Fields[i]
		if len(f.Range) != 2 || f.Range[0] != 0 || f.Range[1] != hi || !f.RangeSoft {
			t.Errorf("%s: %v %v, want 0 to %v", f.Path, f.Range, f.RangeSoft, hi)
		}
	}
	u := &Setup{CarName: "unknown_car"}
	u.Fields = append(u.Fields, intField("basicSetup.alignment.camber[0]"), intField("basicSetup.tyres.tyrePressure[0]"))
	applyLimits(u)
	for _, f := range u.Fields {
		if f.Range != nil {
			t.Error("a limit for an unknown car:", f.Path, f.Range)
		}
	}
}
