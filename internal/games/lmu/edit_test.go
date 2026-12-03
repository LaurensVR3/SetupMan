package lmu

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStepTextFit(t *testing.T) {
	cases := []struct {
		texts map[int]string
		step  int
		want  string
	}{
		{map[int]string{24: "-2.0 °", 28: "-1.6 °"}, 26, "-1.8 °"},
		{map[int]string{24: "-2.0 °", 28: "-1.6 °"}, 44, "0.0 °"}, // never "-0.0"
		{map[int]string{14: "-0.125 °", 17: "0.063 °"}, 16, "0.000 °"},
		{map[int]string{14: "-0.125 °", 17: "0.063 °"}, 15, "-0.063 °"}, // halves away from zero, as LMU
		{map[int]string{0: "5.0 cm", 32: "8.2 cm"}, 10, "6.0 cm"},
		{map[int]string{40: "47.0:53.0", 30: "52.0:48.0"}, 36, "49.0:51.0"},
		{map[int]string{16: "2", 15: "3"}, 10, "8"},
		{map[int]string{40: "47.0:53.0", 46: "45.5:54.5"}, 41, "46.8:53.3"}, // 0.25 per step; halves rounded away from zero as LMU does for toe (R-92 checks bias)
		{map[int]string{0: "9,400", 10: "9,900"}, 20, "10,400"},
		{map[int]string{13: "13% (4.2 laps)", 100: "100% (32.6 laps)"}, 50, "50% (16.3 laps)"},
	}
	for _, c := range cases {
		f := fitForm(c.texts)
		if f == nil {
			t.Errorf("%v: no fit", c.texts)
			continue
		}
		if got := f.text(c.step); got != c.want {
			t.Errorf("%v step %d: %q, want %q", c.texts, c.step, got, c.want)
		}
	}
	if fitForm(map[int]string{0: "1", 1: "2", 2: "5"}) != nil {
		t.Error("a setting that doesn't go up evenly has no fit")
	}
	if fitForm(map[int]string{3: "-1.8 °"}) != nil {
		t.Error("one step is not enough")
	}
}

func readGT3(t *testing.T) []byte {
	raw, err := os.ReadFile("testdata/gt3.svm")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestEditSetup(t *testing.T) {
	raw := bytes.ReplaceAll(readGT3(t), []byte("\n"), []byte("\r\n")) // LMU writes CRLF
	g := New()
	fields, err := g.ParseSetup(raw)
	if err != nil {
		t.Fatal(err)
	}
	// front camber 26 = -1.8 ° and rear 28 = -1.6 ° (gt3.svm): one axle each, so no fit yet
	if f := field(t, fields, "FRONTLEFT.CamberSetting"); f.StepTexts != nil {
		t.Errorf("one known step gives no texts: %v", f.StepTexts)
	}
	out, err := g.EditSetup(raw, map[string]string{"FRONTLEFT.CamberSetting": "27", "CONTROLS.RearBrakeSetting": "40"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	cam := field(t, after, "FRONTLEFT.CamberSetting")
	if cam.Num != 27 || cam.Shown != "" || cam.Note == "" {
		t.Errorf("an unknown text is left out and noted: %+v", cam)
	}
	if f := field(t, after, "FRONTRIGHT.CamberSetting"); f.Num != 26 || f.Shown != "-1.8 °" {
		t.Errorf("the other wheel keeps its line: %+v", f)
	}
	// every other line is byte for byte the same, CRLF line ends included
	a, b := strings.Split(string(raw), "\n"), strings.Split(string(out), "\n")
	if len(a) != len(b) {
		t.Fatalf("%d lines, was %d", len(b), len(a))
	}
	diff := 0
	for i := range a {
		if a[i] != b[i] {
			diff++
			if strings.HasSuffix(a[i], "\r") != strings.HasSuffix(b[i], "\r") {
				t.Errorf("line end changed: %q", b[i])
			}
		}
	}
	if diff != 2 {
		t.Errorf("%d lines changed, want 2", diff)
	}

	// a second setup of the car with the other camber: both texts known, so steps in between are worked out
	other := []byte(strings.Replace(string(raw), "CamberSetting=26//-1.8 °", "CamberSetting=22//-2.2 °", 1))
	if _, err := g.ParseSetup(other); err != nil {
		t.Fatal(err)
	}
	fields, _ = g.ParseSetup(raw)
	if f := field(t, fields, "FRONTRIGHT.CamberSetting"); f.StepTexts[24] != "-2.0 °" || f.StepTexts[0] != "-4.4 °" {
		t.Errorf("worked-out texts for the right wheel too: %v", f.StepTexts)
	}
	out, err = g.EditSetup(raw, map[string]string{"FRONTLEFT.CamberSetting": "25"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ = Parse(out)
	if f := field(t, after, "FRONTLEFT.CamberSetting"); f.Shown != "-1.9 °" || f.Note != "" {
		t.Errorf("known text written: %+v", f)
	}

	for _, bad := range []map[string]string{
		{"GENERAL.FuelCapacitySetting": "3"}, // always step 0
		{"HEADER.VehicleClassSetting": "1"},
		{"FRONTLEFT.CamberSetting": "-1"},
		{"FRONTLEFT.CamberSetting": "2.5"},
		{"NOPE.Setting": "1"},
	} {
		if _, err := g.EditSetup(raw, bad); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}

func TestEditFuel(t *testing.T) {
	raw := readGT3(t)
	g := New()
	g.ParseSetup(raw)
	// FuelSetting 83 = 0.84 in gt3.svm; another setup of the car teaches 0.16 at 15
	other := strings.Replace(string(raw), "FuelSetting=83//0.84", "FuelSetting=15//0.16", 1)
	g.ParseSetup([]byte(other))
	out, err := g.EditSetup(raw, map[string]string{"GENERAL.FuelSetting": "49"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := Parse(out)
	if f := field(t, after, "GENERAL.FuelSetting"); f.Shown != "0.50" {
		t.Errorf("fuel ratio %+v", f)
	}
	if f := field(t, after, "GENERAL.FuelCapacitySetting"); f.Shown != "50.0l (19.7 laps)" || f.Hidden {
		t.Errorf("litres = ratio × energy, laps in proportion: %+v", f)
	}
	// without known texts, the litres can't be worked out: the line has no text and is hidden
	out, err = New().EditSetup(raw, map[string]string{"GENERAL.FuelSetting": "49"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ = Parse(out)
	if f := field(t, after, "GENERAL.FuelCapacitySetting"); f.Shown != "" || !f.Hidden || f.Value != "0" {
		t.Errorf("unknown fuel: %+v", f)
	}
}

// The real setups in SampleSetups: every changeable step can be written and read back.
func TestEditSamples(t *testing.T) {
	files, _ := filepath.Glob("../../../SampleSetups/Le Mans Ultimate/*.svm")
	if len(files) == 0 {
		t.Skip("no sample setups")
	}
	g := New()
	for _, p := range files {
		raw, err := os.ReadFile(p) // a copy in memory; SampleSetups is never written
		if err != nil {
			t.Fatal(err)
		}
		fields, err := g.ParseSetup(raw)
		if err != nil {
			t.Fatal(err)
		}
		edits := map[string]string{}
		for _, f := range fields {
			if changeable(f) {
				edits[f.Path] = "3"
			}
		}
		if _, err := g.EditSetup(raw, edits); err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
		}
	}
}
