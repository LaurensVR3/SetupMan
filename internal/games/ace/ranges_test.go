package ace

import (
	"os"
	"strings"
	"testing"
)

func TestRanges(t *testing.T) {
	const mx5 = "ks_mazda_mx5_nd_cup_preset_mx5ndcup_mech_1_preset_mx5ndcup_visual_1"
	for _, w := range []string{"0", "1", "2", "3"} {
		if l, ok := limitOf(mx5, "4["+w+"].2"); !ok || l.Min != -3.8 || l.Max != -1 {
			t.Error(w, l, ok)
		}
	}
	for _, c := range [][2]string{{mx5, "4[0].1"}, {"ks_ferrari_296_gt3_preset_x", "4[0].2"}, {"", "4[0].2"}, {"ks_mazda_mx5_nd_cup2_preset_x", "4[0].2"}} {
		if _, ok := limitOf(c[0], c[1]); ok {
			t.Error("a limit for", c)
		}
	}
	// the owner's MX-5 setup, when there
	for _, p := range []string{"../../../SampleSetups/Assetto Corsa Evo"} {
		found := 0
		walkSetups(p, func(b []byte) {
			if !strings.Contains(string(b), "ks_mazda_mx5_nd_cup_preset") {
				return
			}
			found++
			g := &Game{}
			for _, bad := range []string{"-0.5", "-3.9", "0"} {
				if _, err := g.EditSetup(b, map[string]string{"4[0].2": bad}); err == nil || !strings.Contains(err.Error(), "between -3.8 and -1") {
					t.Errorf("camber %s: %v", bad, err)
				}
			}
			for _, good := range []string{"-3.8", "-1", "-2"} {
				if _, err := g.EditSetup(b, map[string]string{"4[0].2": good}); err != nil {
					t.Errorf("camber %s: %v", good, err)
				}
			}
			fs, err := Parse(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range fs {
				if f.Path == "4[0].2" && (len(f.Range) != 2 || f.EditStep != 0.1) {
					t.Error("no range on the page")
				}
			}
		})
		t.Logf("%d MX-5 setups checked in %s", found, p)
	}
}

// The optional file: used for its own game build only, and it can list the only values possible.
func TestLimitsFile(t *testing.T) {
	old, oldBuild := LimitsFile, steamBuild
	defer func() { LimitsFile, steamBuild, limits.file = old, oldBuild, "" }()
	build := "100"
	steamBuild = func() string { return build }
	const car = "ks_test_car_preset_x"
	use := func(content string) {
		p := t.TempDir() + "/limits.json"
		os.WriteFile(p, []byte(content), 0o644)
		LimitsFile, limits.file = p, ""
	}
	good := `{"build":"100","cars":{"ks_test_car":{"4[0].2":{"min":-4,"max":-2,"step":0.1,"adjustable":true},
		"1.1[0]":{"min":10000,"max":40000,"step":0,"adjustable":true,"values":[10000,12500,30000,40000]},
		"1.2":{"min":7,"max":7,"step":1,"adjustable":false}}}}`
	use(good)
	if l, ok := limitOf(car, "4[0].2"); !ok || !l.ok() || !l.allows(-4) || !l.allows(-2) || l.allows(-1.9) || l.allows(-4.1) {
		t.Error(l, ok)
	}
	if l, ok := limitOf(car, "1.1[0]"); !ok || !l.allows(30000) || l.allows(29000) || l.allows(80000) {
		t.Error(l, ok)
	}
	if l, ok := limitOf(car, "1.2"); !ok || l.ok() {
		t.Error("not adjustable:", l, ok)
	}
	if _, ok := limitOf("ks_other_preset_x", "4[0].2"); ok {
		t.Error("another car")
	}
	if _, ok := limitOf("ks_mazda_mx5_nd_cup_preset_x", "4[0].2"); !ok {
		t.Error("what was seen in the game counts for cars the file doesn't have")
	}
	build = "101" // the game was updated
	limits.file = ""
	if _, ok := limitOf(car, "4[0].2"); ok {
		t.Error("limits of an older game were used")
	}
	for _, bad := range []string{"", "{", `{"cars":{"ks_test_car":{"4[0].2":{"min":0,"max":1,"adjustable":true}}}}`} {
		build = ""
		use(bad)
		if _, ok := limitOf(car, "4[0].2"); ok {
			t.Errorf("used: %q", bad)
		}
	}
	LimitsFile, limits.file = t.TempDir()+"/none.json", ""
	if _, ok := limitOf(car, "4[0].2"); ok {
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
