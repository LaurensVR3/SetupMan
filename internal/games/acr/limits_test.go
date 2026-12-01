package acr

import "testing"

func TestLimits(t *testing.T) {
	if len(limits) < 20 {
		t.Fatalf("%d cars with limits", len(limits))
	}
	n := 0
	for car, per := range limits {
		for key, l := range per {
			n++
			if !(l[1] > l[0]) || !(l[2] > 0) {
				t.Errorf("%s %s: %v", car, key, l)
			}
		}
	}
	if n < 700 {
		t.Errorf("%d limits", n)
	}
	r := record("YT", "Munster", "32.000000")
	rec, err := ReadRecord(r)
	if err != nil {
		t.Fatal(err)
	}
	rec.Car = "VWPoloGTIR5"
	fs := fields(rec)
	for _, f := range fs {
		if f.Path != "Wheels.FrontLeft.TyrePressure" {
			continue
		}
		if len(f.Range) != 2 || f.Range[0] != 10 || f.Range[1] != 40 || !f.RangeSoft || f.EditStep != 1 {
			t.Errorf("%+v", f)
		}
		return
	}
	t.Error("no tyre pressure")
}
