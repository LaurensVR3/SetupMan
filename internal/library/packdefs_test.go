package library

import (
	"path/filepath"
	"strings"
	"testing"

	"setupman/internal/game"
	"setupman/internal/store"
)

// Saved data packs (Q-DP5, Q-FB2): rules pick up new setups, the newest version counts, and the changes since
// the last export are listed. Deleted setups and lost laps are named, they don't stop the pack.
func TestPackDefs(t *testing.T) {
	tele := t.TempDir()
	g := &motecGame{tele: tele}
	g.installed, g.folder, g.live = true, setupFolder(t), game.LiveUnknown
	l, st := newLib(t, &g.fakeGame)
	l.games = []game.Game{g}
	s := st.Load()
	s.Initials = "ABC"
	st.Save(s)
	l.Apply()
	td, _ := l.Track("acc", "ferrari_296_gt3", "spa")
	a, b := td.SetupIDs[0], td.SetupIDs[1]

	src, err := l.PackSources()
	if err != nil || len(src) != 1 || len(src[0].Cars) != 2 || !src[0].Tele {
		t.Fatalf("sources: %+v %v", src, err)
	}
	for _, bad := range []PackDef{{Name: " "}, {Name: strings.Repeat("n", 61)}, {Name: "x", PackRequest: PackRequest{Rules: []PackRule{{Kind: "car", Game: "acc"}}}},
		{Name: "x", PackRequest: PackRequest{Rules: []PackRule{{Kind: "other", Game: "acc", Car: "c"}}}}, {Name: "x", ID: "unknown"}} {
		if _, err := l.SavePackDef(bad); err == nil {
			t.Errorf("accepted: %+v", bad)
		}
	}
	d, err := l.SavePackDef(PackDef{Name: " Team ", PackRequest: PackRequest{Setups: []PackSetupReq{{ID: a, Telemetry: PackTeleNone, Note: true}},
		Rules: []PackRule{{Kind: RuleCar, Game: "acc", Car: "Ferrari_296_GT3", Telemetry: PackTeleNone}}}})
	if err != nil || d.ID == "" || d.Name != "Team" {
		t.Fatal(d, err)
	}
	got, err := l.PackDef(d.ID)
	if err != nil || len(got.Setups) != 1 || len(got.Rules) != 1 {
		t.Fatal(got, err)
	}
	pv, err := l.PreviewPack(got.PackRequest)
	if err != nil || len(pv.Setups) != 2 {
		t.Fatalf("a picked setup and the rule give two, each once: %+v %v", pv, err)
	}
	items, err := l.PackItems(got.PackRequest)
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	if err := l.NotePackExport(d.ID, items); err != nil {
		t.Fatal(err)
	}
	// since then: a new setup, a new version, a deleted one
	ns := &store.Setup{Game: "acc", Car: "ferrari_296_gt3", Track: "monza", Name: "Newcomer"}
	l.db.InsertSetup(ns)
	v, _ := l.db.LatestVersion(a)
	l.db.InsertVersion(&store.Version{SetupID: ns.ID, Fingerprint: "x", Content: v.Content, Source: "edited"})
	if _, err := l.EditSetup(a, map[string]string{"basicSetup.strategy.fuel": "61"}, ""); err != nil {
		t.Fatal(err)
	}
	l.db.SetDeleted(b, td.Setups[0].Modified)
	got, _ = l.PackDef(d.ID)
	if got.Exported == nil {
		t.Error("the export wasn't remembered")
	}
	pv, err = l.PreviewPackDef(d.ID, got.PackRequest)
	if err != nil || pv.Changes == nil || len(pv.Changes.Added) != 1 || !strings.HasPrefix(pv.Changes.Added[0], "Newcomer") || len(pv.Changes.Updated) != 1 || len(pv.Changes.Removed) != 1 {
		t.Fatalf("changes: %+v %v", pv.Changes, err)
	}
	// a setup picked by hand that was deleted, and a lap that is gone
	pv, err = l.PreviewPack(PackRequest{Setups: []PackSetupReq{{ID: a}, {ID: b}, {ID: 99999}}, Laps: []PackLapReq{{FileID: 12345, N: 1}}})
	if err != nil || len(pv.Setups) != 1 || len(pv.Warnings) != 3 {
		t.Errorf("warnings: %+v %v", pv, err)
	}
	// saving again keeps what was exported
	got.Name = "Team 2"
	if d2, err := l.SavePackDef(*got); err != nil || d2.Exported == nil || len(d2.Items) != 2 {
		t.Errorf("%+v %v", d2, err)
	}
	// the fastest-lap rule
	writeLD(t, filepath.Join(tele, "Spa-ferrari_296_gt3-3-2026.11.20-13.35.35.ld"))
	old := teleBusyFile
	teleBusyFile = 0
	defer func() { teleBusyFile = old }()
	l.teleSync("acc")
	if _, err := l.db.ExecForTest(`UPDATE telemetry_laps SET dist_m = 5000, full = complete`); err != nil {
		t.Fatal(err)
	}
	pv, err = l.PreviewPack(PackRequest{Rules: []PackRule{{Kind: RuleFastest, Game: "acc"}}})
	if err != nil || pv.Laps != 1 || len(pv.Setups) != 0 {
		t.Errorf("fastest laps: %+v %v", pv, err)
	}
	if err := l.DeletePackDef(d.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := l.PackDefs(); len(list) != 0 {
		t.Errorf("not deleted: %+v", list)
	}
	if l.DeletePackDef(d.ID) == nil {
		t.Error("deleted twice")
	}
}
