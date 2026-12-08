package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsWhenMissingOrDamaged(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "settings.json"))
	if got := s.Load(); got.Theme != "system" || got.Threshold != 95 || !got.DownloadLogos {
		t.Errorf("defaults wrong: %+v", got)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{broken"), 0o644)
	if got := s.Load(); got.Threshold != 95 {
		t.Errorf("damaged file should give defaults: %+v", got)
	}
}

func TestSaveLoad(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "sub", "settings.json"))
	st := Defaults()
	st.Theme = "dark"
	st.Threshold = 90.5
	st.DownloadLogos = false
	st.Games["acc"] = Game{Visibility: VisShow, Folder: `C:\x`}
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	got := s.Load()
	if got.Theme != "dark" || got.Threshold != 90.5 || got.DownloadLogos || got.Games["acc"].Folder != `C:\x` {
		t.Errorf("round trip: %+v", got)
	}
	bad := st
	bad.Theme = "pink"
	if s.Save(bad) == nil {
		t.Error("invalid theme accepted")
	}
	bad = st
	bad.Games = map[string]Game{"acc": {Visibility: "maybe"}}
	if s.Save(bad) == nil {
		t.Error("invalid visibility accepted")
	}
}

func TestMigratePhase1(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	os.WriteFile(p, []byte(`{"folder":"C:\\Dev\\ACC Setups","threshold":93}`), 0o644)
	got := NewStore(p).Load()
	if got.Threshold != 93 || !got.DownloadLogos || got.Theme != "system" {
		t.Errorf("old values / defaults wrong: %+v", got)
	}
	if g := got.Games["acc"]; g.Visibility != VisShow || g.Folder != `C:\Dev\ACC Setups` {
		t.Errorf("folder not migrated: %+v", got.Games)
	}
}

func TestManagedFor(t *testing.T) {
	g := Game{Managed: true, ManagedFolder: `C:\Users\x\Setups`}
	if !g.ManagedFor(`c:\users\x\setups\`) {
		t.Error("same folder, other case")
	}
	if g.ManagedFor(`C:\Other`) || g.ManagedFor("") {
		t.Error("other folder counted as managed")
	}
	if (Game{Managed: true}).ManagedFor(`C:\Users\x\Setups`) {
		t.Error("no managed folder counted as managed")
	}
}

// Settings that can't be read are kept before they are replaced by the defaults.
func TestDamagedSettingsAreKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte(`{"theme":"dark", half`), 0o644)
	s := NewStore(p)
	if s.Load().Theme != "system" {
		t.Error("no defaults")
	}
	if err := s.Save(Defaults()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p + ".damaged"); string(b) != `{"theme":"dark", half` {
		t.Errorf("%q", b)
	}
}

// The lap timer area for auto sync (D-306) must lie on the picture.
func TestTimerArea(t *testing.T) {
	v := VideoDefaults()
	v.Timers = map[string]TimerArea{"acc": {X: 0.3, Y: 0.05, W: 0.04, H: 0.04, Aspect: 32.0 / 9}}
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, a := range []TimerArea{{X: 0.98, Y: 0, W: 0.05, H: 0.1, Aspect: 1.7}, {X: 0.1, Y: 0.1, W: 0, H: 0.1, Aspect: 1.7}, {X: 0.1, Y: 0.1, W: 0.1, H: 0.1}} {
		v.Timers = map[string]TimerArea{"acc": a}
		if v.Validate() == nil {
			t.Errorf("%+v accepted", a)
		}
	}
}

// A timer area marked as on the HUD keeps that mark through saving (D-312).
func TestTimerAreaHUD(t *testing.T) {
	b, err := json.Marshal(TimerArea{X: 0.3, Y: 0.05, W: 0.04, H: 0.04, Aspect: 32.0 / 9, HUD: true})
	if err != nil {
		t.Fatal(err)
	}
	var a TimerArea
	if err := json.Unmarshal(b, &a); err != nil || !a.HUD {
		t.Fatalf("%s gave %+v (%v)", b, a, err)
	}
	var old TimerArea // marked before 1.1.0: not on the HUD
	if err := json.Unmarshal([]byte(`{"x":0.3,"y":0.05,"w":0.04,"h":0.04,"aspect":3.5}`), &old); err != nil || old.HUD {
		t.Fatalf("%+v (%v)", old, err)
	}
}
