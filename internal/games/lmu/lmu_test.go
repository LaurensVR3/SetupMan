package lmu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"setupman/internal/game"
	"setupman/internal/setup"
)

// testdata/gt3.svm is cut down from setups saved by LMU (2026-12-02, in Italian): the same header and lines.

func field(t *testing.T, fields []setup.Field, path string) setup.Field {
	t.Helper()
	for _, f := range fields {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no field %s", path)
	return setup.Field{}
}

func TestParse(t *testing.T) {
	raw, err := os.ReadFile("testdata/gt3.svm")
	if err != nil {
		t.Fatal(err)
	}
	fields, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := carID(fields); got != "911GT3R_2024" {
		t.Errorf("car id %q", got)
	}
	ratio := field(t, fields, "GENERAL.FuelSetting")
	if ratio.Num != 83 || ratio.Shown != "0.84" || ratio.Label != "Fuel ratio" || ratio.Excluded {
		t.Errorf("fuel ratio %+v", ratio)
	}
	if f := field(t, fields, "GENERAL.FuelCapacitySetting"); f.Shown != "84.0l (33.1 laps)" || !f.Excluded || f.Hidden {
		t.Errorf("fuel: shown, not compared (always step 0): %+v", f)
	}
	cam := field(t, fields, "FRONTRIGHT.CamberSetting")
	if cam.Label != "Camber FR" || cam.Col != "Right front" || cam.Shown != "-1.8 °" || cam.Section != "Alignment" || cam.Num != 26 {
		t.Errorf("camber %+v", cam)
	}
	for _, p := range []string{"GENERAL.CGHeightSetting", "GENERAL.WedgeSetting", "GENERAL.Pitstop1Setting", "SUSPENSION.Front3rdPackerSetting", "DRIVELINE.Gear1Setting"} {
		if f := field(t, fields, p); !f.Hidden || !f.NoEdit || !f.Excluded {
			t.Errorf("a setting the car can't change must be hidden: %+v", f)
		}
	}
	if f := field(t, fields, "SUSPENSION.RearAntiSwaySetting"); f.Hidden || f.Shown != "Separata" {
		t.Errorf("a disconnected anti-roll bar is a setting: %+v", f)
	}
	if f := field(t, fields, "CONTROLS.BrakeMigrationSetting"); f.Shown != "0.0" {
		t.Errorf("brake migration %+v", f)
	}
	if f := field(t, fields, "BASIC.Downforce"); !f.Excluded {
		t.Errorf("simple setup sliders are not part of the values: %+v", f)
	}
	if _, err := Parse([]byte("[CAR]\nMODEL=ks_bmw\n")); err == nil {
		t.Error("an AC setup must not read as an LMU setup")
	}
}

func TestClasses(t *testing.T) {
	for in, want := range map[string][2]string{
		"ELMS2026 GT3 Porsche_911_GT3_R_LMGT3": {"GT3", "Porsche_911_GT3_R_LMGT3"},
		"GT3 Porsche_911_GT3_R_LMGT3 WEC2025":  {"GT3", "Porsche_911_GT3_R_LMGT3"},
	} {
		if c, car := classes(in); c != want[0] || car != want[1] {
			t.Errorf("%s: %q %q", in, c, car)
		}
	}
	g := New()
	c := g.carOf([]setup.Field{{Path: "HEADER.VehicleClassSetting", Value: `"GT3 Porsche_911_GT3_R_LMGT3 WEC2025"`}})
	if c.ID != "Porsche_911_GT3_R_LMGT3" || c.Name != "Porsche 911 GT3 R" || c.Class != "GT3" || c.Brand != "Porsche" {
		t.Errorf("car without a VEH line: %+v", c)
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string]string{"Pitstop1Setting": "Pitstop 1", "FWSetting": "FW", "GearAutoUpShiftSetting": "Gear auto up shift", "Front3rdPackerSetting": "Front 3rd packer"} {
		if got := words(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestScanTrackFolders(t *testing.T) {
	root := t.TempDir()
	raw, _ := os.ReadFile("testdata/gt3.svm")
	os.MkdirAll(filepath.Join(root, "Sebring"), 0o755)
	os.WriteFile(filepath.Join(root, "Sebring", "quali.svm"), raw, 0o644)
	os.WriteFile(filepath.Join(root, "Sebring", "notes.txt"), []byte("x"), 0o644)
	g := New()
	s, err := g.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cars) != 1 || s.Cars[0].ID != "911GT3R_2024" || s.Cars[0].Name != "Porsche 911 GT3 R" || s.Cars[0].Class != "GT3" {
		t.Fatalf("cars %+v", s.Cars)
	}
	tr := s.Cars[0].Tracks
	if len(tr) != 1 || tr[0].Folder != "Sebring" || len(tr[0].Setups) != 1 || tr[0].Setups[0].RelPath != "Sebring/quali.svm" {
		t.Fatalf("tracks %+v", tr)
	}
	if len(s.Ignored) != 1 {
		t.Errorf("ignored %+v", s.Ignored)
	}
	if name, _, _ := g.CarInfo("911GT3R_2024"); name != "Porsche 911 GT3 R" {
		t.Errorf("car name for telemetry: %q", name)
	}
	if got := game.SetupDir(g, "911GT3R_2024", "Sebring"); got != "Sebring" {
		t.Errorf("a new setup goes in the track folder, got %q", got)
	}
}

// The owner's sample setups (git-ignored), when present: every one reads, all for the same car.
func TestSampleSetups(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "..", "SampleSetups", "Le Mans Ultimate", "*.svm"))
	if len(files) == 0 {
		t.Skip("no LMU sample setups")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		fields, err := Parse(raw)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
			continue
		}
		shown := 0
		for _, fl := range fields {
			if !fl.Hidden {
				shown++
			}
		}
		if id := carID(fields); id != "911GT3R_2024" || shown < 40 {
			t.Errorf("%s: car %q, %d settings shown", filepath.Base(f), id, shown)
		}
	}
}

// The car's name as LMU writes it, not split at its capitals (rig 2026-12-02: "Mc Laren 720 S LMGT3 Evo").
func TestCarNameKeepsCapitals(t *testing.T) {
	svm := "VehicleClassSetting=\"GT3 McLaren_720S_LMGT3_Evo WEC2026\"\r\n" +
		`//VEH=D:\Steam\Le Mans Ultimate\Installed\Vehicles\McLaren_720sGT3Evo_2023\1.29\10_26_GARA16926271.VEH` + "\r\n"
	fields, err := Parse([]byte(svm))
	if err != nil {
		t.Fatal(err)
	}
	if c := New().carOf(fields); c.ID != "McLaren_720sGT3Evo_2023" || c.Name != "McLaren 720S LMGT3 Evo" || c.Brand != "McLaren" || c.Class != "GT3" {
		t.Errorf("car %+v", c)
	}
}

// Lines a newer LMU might write (an unknown header line, a marker, a very long note) are skipped, never a
// reason to refuse the setup (code review 2026-12-06, D-279).
func TestParseUnknownLines(t *testing.T) {
	raw, err := os.ReadFile("testdata/gt3.svm")
	if err != nil {
		t.Fatal(err)
	}
	want, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	extra := strings.Replace(string(raw), "[GENERAL]", "Setup Version=2\nMARKER\n[NEW SECTION\nNotes=\""+strings.Repeat("x", 200_000)+"\"\n[GENERAL]", 1)
	got, err := Parse([]byte(extra))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(got) != len(want)+1 { // the note is a field; the other lines are skipped
		t.Errorf("%d fields, want %d", len(got), len(want)+1)
	}
	if _, err := Parse([]byte("just text\n[X]\nA=1\n")); err == nil {
		t.Error("a file without VehicleClassSetting taken as a setup")
	}
}
