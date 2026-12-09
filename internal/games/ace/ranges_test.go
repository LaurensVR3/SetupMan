package ace

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The limits of every car are built in; enforced for the build they were made from, else only pointed out.
func TestBuiltInLimits(t *testing.T) {
	old, oldBuild := LimitsFile, steamBuild
	defer func() { LimitsFile, steamBuild, limits.file, limits.checked = old, oldBuild, "", time.Time{} }()
	d := builtIn()
	if len(d.Cars) < 70 || d.Build == "" {
		t.Fatal(len(d.Cars), d.Build)
	}
	for car, set := range d.Cars {
		for p, l := range set {
			if l.ok() && l.Step < 0 { // a few are the wrong way round in the game: not ok(), so not used
				t.Error(car, p, l)
			}
		}
	}
	LimitsFile = ""
	const mx5 = "ks_mazda_mx5_nd_cup_preset_mx5ndcup_mech_1_preset_mx5ndcup_visual_1"
	for _, c := range []struct {
		build string
		exact bool
	}{{d.Build, true}, {"1", false}, {"", false}} {
		steamBuild = func() string { return c.build }
		limits.checked = time.Time{}
		if l, exact, ok := limitOf(mx5, "4[2].2"); !ok || l.Min != -3.8 || l.Max != -1 || exact != c.exact {
			t.Error(c, l, exact, ok)
		}
		found := 0
		walkSetups("../../../SampleSetups/Assetto Corsa Evo", func(b []byte) {
			if !strings.Contains(string(b), "ks_mazda_mx5_nd_cup_preset") {
				return
			}
			found++
			g := &Game{}
			for x, good := range map[string]bool{"-0.5": false, "-3.9": false, "-3.8": true, "-1": true, "-2": true} {
				_, err := g.EditSetup(b, map[string]string{"4[0].2": x})
				if (err == nil) != (good || !c.exact) {
					t.Errorf("build %q, camber %s: %v", c.build, x, err)
				}
			}
			fs, err := Parse(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range fs {
				if f.Path == "4[0].2" && (len(f.Range) != 2 || f.RangeSoft == c.exact || f.EditStep != 0.1) {
					t.Errorf("%+v", f)
				}
			}
		})
		t.Logf("build %q: %d MX-5 setups checked", c.build, found)
	}
	if _, _, ok := limitOf("ks_unknown_preset_x", "4[0].2"); ok {
		t.Error("a limit for a car that doesn't exist")
	}
}

// The optional file: used for its own game build only, and it can list the only values possible.
func TestLimitsFile(t *testing.T) {
	old, oldBuild := LimitsFile, steamBuild
	defer func() { LimitsFile, steamBuild, limits.file, limits.checked = old, oldBuild, "", time.Time{} }()
	build := "100"
	steamBuild = func() string { return build }
	const car = "ks_test_car_preset_x"
	use := func(content string) {
		p := t.TempDir() + "/limits.json"
		os.WriteFile(p, []byte(content), 0o644)
		LimitsFile, limits.file, limits.checked = p, "", time.Time{}
	}
	good := `{"build":"100","cars":{"ks_test_car":{"4[0].2":{"min":-4,"max":-2,"step":0.1,"adjustable":true},
		"1.1[0]":{"min":10000,"max":40000,"step":0,"adjustable":true,"values":[10000,12500,30000,40000]},
		"1.2":{"min":7,"max":7,"step":1,"adjustable":false}}}}`
	use(good)
	if l, _, ok := limitOf(car, "4[0].2"); !ok || !l.ok() || !l.allows(-4) || !l.allows(-2) || l.allows(-1.9) || l.allows(-4.1) {
		t.Error(l, ok)
	}
	if l, _, ok := limitOf(car, "1.1[0]"); !ok || !l.allows(30000) || l.allows(29000) || l.allows(80000) {
		t.Error(l, ok)
	}
	if l, _, ok := limitOf(car, "1.2"); !ok || l.ok() {
		t.Error("not adjustable:", l, ok)
	}
	if _, _, ok := limitOf("ks_other_preset_x", "4[0].2"); ok {
		t.Error("another car")
	}
	if _, _, ok := limitOf("ks_mazda_mx5_nd_cup_preset_x", "4[0].2"); !ok {
		t.Error("the built-in limits count for cars the file doesn't have")
	}
	build = "101" // the game was updated
	limits.file, limits.checked = "", time.Time{}
	if _, _, ok := limitOf(car, "4[0].2"); ok {
		t.Error("limits of an older game were used")
	}
	for _, bad := range []string{"", "{", `{"cars":{"ks_test_car":{"4[0].2":{"min":0,"max":1,"adjustable":true}}}}`} {
		build = ""
		use(bad)
		if _, _, ok := limitOf(car, "4[0].2"); ok {
			t.Errorf("used: %q", bad)
		}
	}
	LimitsFile, limits.file, limits.checked = t.TempDir()+"/none.json", "", time.Time{}
	if _, _, ok := limitOf(car, "4[0].2"); ok {
		t.Error("no file")
	}
}

func walkSetups(dir string, f func([]byte)) {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		p := dir + "/" + e.Name()
		if e.IsDir() {
			walkSetups(p, f)
		} else if strings.HasSuffix(p, ".carsetup") {
			if b, err := os.ReadFile(p); err == nil {
				f(b)
			}
		}
	}
}

// Since 0.10 the file names the car's preset by its path in the game (D-319).
func TestCarOf(t *testing.T) {
	for in, want := range map[string]string{
		"ks_mazda_mx5_nd_cup_preset_mx5ndcup_mech_1_preset_mx5ndcup_visual_1":                                                        "ks_mazda_mx5_nd_cup",
		`content\cars\ks_mazda_mx5_nd_cup\presets\ks_mazda_mx5_nd_cup_preset_mx5ndcup_mech_1_preset_mx5ndcup_visual_1.carfinalstate`: "ks_mazda_mx5_nd_cup",
		"content/cars/ks_bmw_m4_gt3/presets/ks_bmw_m4_gt3_preset_x.carfinalstate":                                                    "ks_bmw_m4_gt3",
		"something else": "",
	} {
		if got := carOf(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
