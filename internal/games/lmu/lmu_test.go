package lmu

import (
	"os"
	"path/filepath"
	"testing"

	"setupman/internal/game"
	"setupman/internal/setup"
)

// testdata/made-up.svm follows the rFactor 2 .svm layout; it is not a file saved by LMU (D-263 step 1).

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
	raw, err := os.ReadFile("testdata/made-up.svm")
	if err != nil {
		t.Fatal(err)
	}
	fields, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := carClass(fields); got != "Porsche_963 Hypercar" {
		t.Errorf("car %q", got)
	}
	fuel := field(t, fields, "GENERAL.FuelSetting")
	if fuel.Num != 40 || fuel.Shown != "41L (10.2laps)" || fuel.Label != "Fuel" || fuel.Excluded {
		t.Errorf("fuel %+v", fuel)
	}
	cam := field(t, fields, "FRONTRIGHT.CamberSetting")
	if cam.Label != "Camber FR" || cam.Col != "Right front" || cam.Shown != "-2.4 deg" || cam.Section != "Alignment" {
		t.Errorf("camber %+v", cam)
	}
	if f := field(t, fields, "GENERAL.CGHeightSetting"); !f.Hidden || !f.NoEdit {
		t.Errorf("a setting the car can't change must be hidden: %+v", f)
	}
	if f := field(t, fields, "FRONTWING.FWSetting"); !f.Hidden {
		t.Errorf("N/A must be hidden: %+v", f)
	}
	if f := field(t, fields, "GENERAL.Notes"); f.Value != `"quali // low fuel"` || !f.Excluded {
		t.Errorf("notes %+v", f)
	}
	if f := field(t, fields, "BASIC.Downforce"); !f.Excluded {
		t.Errorf("simple setup sliders are not part of the values: %+v", f)
	}
	if _, err := Parse([]byte("[CAR]\nMODEL=ks_bmw\n")); err == nil {
		t.Error("an AC setup must not read as an LMU setup")
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string]string{"Pitstop1Setting": "Pitstop 1", "FWSetting": "FW", "GearAutoUpShiftSetting": "Gear auto up shift"} {
		if got := words(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestScanTrackFolders(t *testing.T) {
	root := t.TempDir()
	raw, _ := os.ReadFile("testdata/made-up.svm")
	os.MkdirAll(filepath.Join(root, "Sebring"), 0o755)
	os.WriteFile(filepath.Join(root, "Sebring", "quali.svm"), raw, 0o644)
	os.WriteFile(filepath.Join(root, "Sebring", "notes.txt"), []byte("x"), 0o644)
	s, err := New().Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cars) != 1 || s.Cars[0].ID != "Porsche_963 Hypercar" || s.Cars[0].Class != "Hypercar" {
		t.Fatalf("cars %+v", s.Cars)
	}
	tr := s.Cars[0].Tracks
	if len(tr) != 1 || tr[0].Folder != "Sebring" || len(tr[0].Setups) != 1 || tr[0].Setups[0].RelPath != "Sebring/quali.svm" {
		t.Fatalf("tracks %+v", tr)
	}
	if len(s.Ignored) != 1 {
		t.Errorf("ignored %+v", s.Ignored)
	}
	if got := game.SetupDir(New(), "Porsche_963 Hypercar", "Sebring"); got != "Sebring" {
		t.Errorf("a new setup goes in the track folder, got %q", got)
	}
}
