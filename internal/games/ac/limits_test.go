package ac

import "testing"

func TestLimitsFromSetupIni(t *testing.T) {
	r := parseRanges([]byte("[CAMBER_LF]\nMIN=-3.8\nMAX=0.8\nSTEP=0.1\nSHOW_CLICKS=0\n[SPRING_RATE_LF]\nMIN=30\nMAX=90\nSTEP=2\nSHOW_CLICKS=0\n[ARB_FRONT]\nMIN=10000\nMAX=40000\nSTEP=5000\nSHOW_CLICKS=2\n[DAMP_BUMP_LF]\nMIN=100\nMAX=900\nSTEP=100\nSHOW_CLICKS=1\n[TOE_OUT_LF]\nMIN=-5\nSTEP=1\n[FUEL]\nMIN=5\nMAX=50\nSTEP=1\nSHOW_CLICKS=0\n"))
	ini := "[CAMBER_LF]\nVALUE=-30\n\n[SPRING_RATE_LF]\nVALUE=40\n\n[ARB_FRONT]\nVALUE=3\n\n[DAMP_BUMP_LF]\nVALUE=4\n\n[TOE_OUT_LF]\nVALUE=1\n\n[FUEL]\nVALUE=3\n\n[CAR]\nMODEL=test_car\n"
	fields, err := Parse([]byte(ini))
	if err != nil {
		t.Fatal(err)
	}
	applyRanges(fields, r)
	applyLimits(fields, r)
	want := map[string][3]float64{"CAMBER_LF": {-38, 8, 0}, "SPRING_RATE_LF": {30, 90, 2}, "ARB_FRONT": {0, 6, 0}, "DAMP_BUMP_LF": {1, 9, 0}, "FUEL": {5, 50, 0}}
	for _, f := range fields {
		w, ok := want[f.Path]
		if !ok {
			if f.Range != nil {
				t.Error("a limit without MAX:", f.Path, f.Range)
			}
			continue
		}
		if len(f.Range) != 2 || f.Range[0] != w[0] || f.Range[1] != w[1] || f.ClickStep != w[2] || f.RangeSoft != (f.Path == "FUEL") {
			t.Errorf("%s: %v step %v soft %v, want %v", f.Path, f.Range, f.ClickStep, f.RangeSoft, w)
		}
		delete(want, f.Path)
	}
	if len(want) > 0 {
		t.Error("not seen:", want)
	}
	g := New()
	g.carRanges.byCar = map[string]map[string]acRange{"test_car": r}
	if err := g.checkLimits([]byte(ini), map[string]string{"CAMBER_LF": "-39"}); g.contentDir() != "" && err == nil {
		t.Error("beyond the limit")
	}
	if err := g.checkLimits([]byte(ini), map[string]string{"CAMBER_LF": "-38", "FUEL": "2"}); err != nil {
		t.Error(err)
	}
}
