package lfm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A real ACC race answer (trimmed; the entry list replaced by two invented entries).
func TestParseACCRace(t *testing.T) {
	body, err := os.ReadFile("testdata/acc_race.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseRace(100001, body, "111")
	if err != nil {
		t.Fatal(err)
	}
	if r.SimID != 1 || r.Track != "Circuit de Paul Ricard" || r.ServerTrack != "paul_ricard_2024" || r.Event != "GO Setups GT3 Sprint Series" {
		t.Errorf("race: %+v", r)
	}
	if !r.Start.Equal(time.Date(2026, 11, 20, 10, 40, 0, 0, time.UTC)) {
		t.Errorf("start %v", r.Start)
	}
	w := r.Weather
	if !w.Known || w.AmbientTemp != 15 || w.CloudLevel != 0.28 || w.Rain != 0.12 || w.Randomness != 1 {
		t.Errorf("weather: %+v", w)
	}
	if len(r.Sessions) != 3 || r.Sessions[2].Type != "R" || r.Sessions[2].Minutes != 40 || r.Sessions[2].Hour != 15 {
		t.Errorf("sessions: %+v", r.Sessions)
	}
	if r.Stops != 1 {
		t.Errorf("stops %d", r.Stops)
	}
	if !r.HasCar || r.CarModel != 32 {
		t.Errorf("driver's car: %+v", r)
	}
	if r.SignedOff() || r.Entries != 2 {
		t.Errorf("driver in the entry list counted as signed off: %+v", r)
	}
	if r2, _ := parseRace(100001, body, "999"); r2.HasCar || !r2.SignedOff() {
		t.Error("car found for a driver who is not in the entry list")
	}
	if (Race{}).SignedOff() {
		t.Error("a race without an entry list counted as signed off")
	}
}

// The next-race answer: only the race numbers are used, and the account fields are not kept.
func TestNextRaceIDsKeepsOnlyRaces(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"user":{"id":111,"email":"x@example.com","password":"hash"},"race":[{"race_id":100001,"track":"x"},{"race_id":100002}]}`)
	}))
	defer srv.Close()
	old := NextURL
	NextURL = srv.URL + "/%s"
	defer func() { NextURL = old }()
	c := New()
	ids, err := c.NextRaceIDs("111")
	if err != nil || len(ids) != 2 || ids[0] != 100001 || ids[1] != 100002 {
		t.Fatalf("ids %v %v", ids, err)
	}
	for _, e := range c.cache {
		if strings.Contains(string(e.body), "email") || strings.Contains(string(e.body), "password") {
			t.Errorf("account fields kept in the cache: %s", e.body)
		}
	}
	if _, err := c.NextRaceIDs("12a"); err == nil {
		t.Error("an LFM ID with letters was accepted")
	}
	// One race instead of a list, and no race at all.
	if got := raceIDs([]byte(`{"race_id": 5}`)); len(got) != 1 || got[0] != 5 {
		t.Errorf("single race: %v", got)
	}
	if got := raceIDs([]byte(`[]`)); len(got) != 0 {
		t.Errorf("no race: %v", got)
	}
}

// A season with fixed times gives its own time, winter and summer; every other race gives UTC.
func TestRaceTimeZone(t *testing.T) {
	season := func(date, slot, zone string) string {
		return `{"race_date":"` + date + `","track":{"track_name":"X"},"event":{"settings":{"seasonSessionConfig":{"timeSlots":{"EU":["` + slot + `"]},"timezone":"` + zone + `"}}}}`
	}
	for _, c := range []struct{ body, want string }{
		{season("2026-12-01 20:00:00", "20:00", "Europe/Berlin"), "2026-12-01T19:00:00Z"},
		{season("2026-07-07 20:00:00", "20:00", "Europe/Berlin"), "2026-07-07T18:00:00Z"},
		{season("2026-12-01 19:00:00", "20:00", "Europe/Berlin"), "2026-12-01T19:00:00Z"}, // not a slot: UTC
		{season("2026-12-01 20:00:00", "20:00", "Nowhere/Land"), "2026-12-01T20:00:00Z"},
		{`{"race_date":"2026-12-01 20:00:00","track":{"track_name":"X"},"event":{"settings":[]}}`, "2026-12-01T20:00:00Z"},
		{`{"race_date":"2026-12-01 20:00:00","track":{"track_name":"X"}}`, "2026-12-01T20:00:00Z"},
	} {
		r, err := parseRace(1, []byte(c.body), "")
		if err != nil || r.Start.Format(time.RFC3339) != c.want {
			t.Errorf("%s: %v %v, want %s", c.body, r.Start, err, c.want)
		}
	}
}

// An AC race (LFM's answer to a real AC race, the entry list replaced by two invented entries): AC races carry
// ACC's settings files too; the AC track's layout follows a bar; no stops and no formation lap.
func TestParseACRace(t *testing.T) {
	body, err := os.ReadFile("testdata/ac_race.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseRace(100002, body, "111")
	if err != nil {
		t.Fatal(err)
	}
	if r.SimID != SimAC || r.ServerTrack != "g333_sachsenring_2022|lfm_event" || r.Event != "Mazda Cup" {
		t.Errorf("race: %+v", r)
	}
	if r.Stops != 0 || r.Formation != "none" {
		t.Errorf("stops %d, formation %q: want 0 and none", r.Stops, r.Formation)
	}
	if !r.HasCar || r.CarModel != 30000 {
		t.Errorf("driver's car: %+v", r)
	}
	if len(r.Sessions) != 3 || r.Sessions[2].Minutes != 20 {
		t.Errorf("sessions: %+v", r.Sessions)
	}
	// With a rolling start the formation lap is not known.
	rolled := strings.Replace(string(body), `"ac_rolling_start_settings": "null"`, `"ac_rolling_start_settings": "{\"laps\":1}"`, 1)
	if r2, _ := parseRace(100002, []byte(rolled), ""); r2.Formation != "" {
		t.Errorf("rolling start: formation %q, want not known", r2.Formation)
	}
}

// ACC races: the server's short formation lap setting.
func TestACCFormation(t *testing.T) {
	var r Race
	readSettings(&r, []byte(`{"settings":{"data":{"shortFormationLap":1}}}`))
	if r.Formation != "short" {
		t.Errorf("short formation lap: %q", r.Formation)
	}
	r = Race{}
	readSettings(&r, []byte(`{"server_settings":{"event":{"data":{}},"settings":{"data":{"shortFormationLap":0}}}}`))
	if r.Formation != "full" {
		t.Errorf("full formation lap: %q", r.Formation)
	}
}

// The car list gives AC's car folder for an LFM car number, asked once and kept.
func TestCarFolder(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		fmt.Fprint(w, `[{"server_value":30000,"server_value_2":"ks_mazda_mx5_cup","sim_id":3},{"server_value":30000,"server_value_2":"","sim_id":1},{"server_value":"7","server_value_2":"x","sim_id":"5"}]`)
	}))
	defer srv.Close()
	old := CarsURL
	CarsURL = srv.URL
	defer func() { CarsURL = old }()
	c := New()
	if got := c.CarFolder(SimAC, 30000); got != "ks_mazda_mx5_cup" {
		t.Errorf("got %q", got)
	}
	if got := c.CarFolder(SimACC, 30000); got != "" {
		t.Errorf("ACC car without a name: %q", got)
	}
	if got := c.CarFolder(5, 7); got != "x" {
		t.Errorf("numbers as text: %q", got)
	}
	if asked != 1 {
		t.Errorf("car list asked %d times", asked)
	}
}
