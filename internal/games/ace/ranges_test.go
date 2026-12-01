package ace

import (
	"os"
	"strings"
	"testing"
)

func TestRanges(t *testing.T) {
	const mx5 = "ks_mazda_mx5_nd_cup_preset_mx5ndcup_mech_1_preset_mx5ndcup_visual_1"
	for _, w := range []string{"0", "1", "2", "3"} {
		if r, ok := rangeOf(mx5, "4["+w+"].2"); !ok || r != [2]float64{-3.8, -1} {
			t.Error(w, r, ok)
		}
	}
	for _, c := range [][2]string{{mx5, "4[0].1"}, {"ks_ferrari_296_gt3_preset_x", "4[0].2"}, {"", "4[0].2"}, {"ks_mazda_mx5_nd_cup2_preset_x", "4[0].2"}} {
		if _, ok := rangeOf(c[0], c[1]); ok {
			t.Error("a range for", c)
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
				if f.Path == "4[0].2" && len(f.Range) != 2 {
					t.Error("no range on the page")
				}
			}
		})
		t.Logf("%d MX-5 setups checked in %s", found, p)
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
