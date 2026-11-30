package acr

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestEditAndReplace(t *testing.T) {
	g := New()
	save := saveFile(record("YT", "Munster", "32.000000"), record("Wet", "Munster", "28.500000"))
	recs, err := ReadSave(save)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := g.EditSetup(recs[0].Raw, map[string]string{"Wheels.FrontLeft.TyrePressure": "9.5", "Differentials.Front.LSDPreload": "100"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := g.ReplaceInSave(save, recs[0].Raw, changed)
	if err != nil {
		t.Fatal(err)
	}
	now, err := ReadSave(out)
	if err != nil || len(now) != 2 {
		t.Fatal(now, err)
	}
	if now[0].Values[0][1] != "9.500000" || now[0].Values[1][1] != "100.000000" || now[0].Values[2] != recs[0].Values[2] || !bytes.Equal(now[1].Raw, recs[1].Raw) {
		t.Errorf("%+v", now)
	}
	at := bytes.Index(out, []byte("CarSetupsSaveGameData\x00")) + len("CarSetupsSaveGameData\x00")
	if n := int(binary.LittleEndian.Uint64(out[at:])); n != len(out)-at-8 {
		t.Errorf("size field %d, want %d", n, len(out)-at-8)
	}
	// back to the old values: the old file, byte for byte
	if back, err := g.ReplaceInSave(out, changed, recs[0].Raw); err != nil || !bytes.Equal(back, save) {
		t.Errorf("changing back does not give the original file: %v", err)
	}
	if _, err := g.ReplaceInSave(out, recs[0].Raw, changed); err == nil {
		t.Error("the game changed the setup meanwhile, and it was overwritten")
	}
	twice := saveFile(record("YT", "Munster", "32.000000"), record("YT", "Munster", "32.000000"))
	if _, err := g.ReplaceInSave(twice, recs[0].Raw, changed); err == nil {
		t.Error("two equal setups: which one was changed?")
	}
	if _, err := g.ReplaceInSave(save, recs[0].Raw, changed[:20]); err == nil {
		t.Error("a broken setup was written")
	}
	if _, err := g.ReplaceInSave(save, nil, changed); err == nil {
		t.Error("nothing to replace")
	}
	for key, val := range map[string]string{"Wheels.FrontLeft.TyrePressure": "x", "Brakes.FrontLeft.Disc": "1", "Wheels.Nowhere.TyrePressure": "30", "Differentials.Front.LSDPreload": "-5"} {
		if _, err := g.EditSetup(recs[0].Raw, map[string]string{key: val}); err == nil {
			t.Errorf("%s = %s was accepted", key, val)
		}
	}
}

// Every setting of every setup in a real save (local, not in the repository), changed one by one.
func TestEditRealSave(t *testing.T) {
	p := os.Getenv("SETUPMAN_ACR_SAVE")
	if p == "" {
		p = filepath.Join("..", "..", "..", "SampleSetups", "Assetto Corsa Rally", SaveFile)
	}
	save, err := os.ReadFile(p)
	if err != nil {
		t.Skip("no AC Rally save here")
	}
	recs, err := ReadSave(save)
	if err != nil {
		t.Fatal(err)
	}
	g, edits := New(), 0
	for _, r := range recs {
		for _, f := range fields(r) {
			if f.EditStep == 0 {
				continue
			}
			c, err := g.EditSetup(r.Raw, map[string]string{f.Path: strconv.FormatFloat(f.Num+f.EditStep, 'f', 6, 64)})
			if f.Kind == "int" && err != nil { // "6" takes no decimals
				c, err = g.EditSetup(r.Raw, map[string]string{f.Path: strconv.Itoa(int(f.Num + f.EditStep))})
			}
			if err != nil {
				t.Errorf("%s: %v", f.Path, err)
				continue
			}
			out, err := g.ReplaceInSave(save, r.Raw, c)
			if err != nil {
				t.Errorf("%s: %v", f.Path, err)
				continue
			}
			if back, err := g.ReplaceInSave(out, c, r.Raw); err != nil || !bytes.Equal(back, save) {
				t.Errorf("%s: changing back differs: %v", f.Path, err)
			}
			edits++
		}
	}
	t.Logf("%d edits in %d setups", edits, len(recs))
}
