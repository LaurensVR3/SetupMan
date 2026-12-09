package server

// Telemetry suite API (spec D-159 … D-162).

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"setupman/internal/history"
	"setupman/internal/library"
)

func (s *Server) registerTelemetry() {
	s.mux.HandleFunc("GET /api/telemetry", s.handleTelemetry)
	s.mux.HandleFunc("GET /api/telemetry/games/{game}/files", s.handleTelemetryFiles)
	s.mux.HandleFunc("POST /api/telemetry/games/{game}/reindex", s.handleTelemetryReindex)
	s.mux.HandleFunc("GET /api/telemetry/files/{id}", s.handleTelemetryFile)
	s.mux.HandleFunc("GET /api/telemetry/files/{id}/laps/{n}", s.handleTelemetryLap)
	s.mux.HandleFunc("GET /api/telemetry/files/{id}/laps/{n}/best", s.handleTelemetryBestLap)
	s.mux.HandleFunc("GET /api/telemetry/files/{id}/stint", s.handleTelemetryStint)
	s.mux.HandleFunc("PUT /api/telemetry/files/{id}/setup", s.handleTelemetrySetup)
	s.mux.HandleFunc("PUT /api/telemetry/files/{id}/note", s.handleTelemetryNote)
	s.mux.HandleFunc("PUT /api/telemetry/files/{id}/laps/{n}/reference", s.handleTelemetryReference)
	s.mux.HandleFunc("GET /api/telemetry/files/{id}/delete", s.handleDeletePlan)
	s.mux.HandleFunc("POST /api/telemetry/files/{id}/delete", s.handleDeleteTelemetry)
	s.mux.HandleFunc("GET /api/telemetry/presets", s.handleGetPresets)
	s.mux.HandleFunc("PUT /api/telemetry/presets", s.handlePutPresets)
	s.mux.HandleFunc("GET /api/setups/{id}/telemetry", s.handleSetupTelemetry)
	s.mux.HandleFunc("GET /api/sessions/{id}/telemetry", s.handleSessionTelemetry)
}

// telePreset is one of the user's own channel sets in Lap analysis (issue #6, D-206). They are kept
// in SetupMan's library, so every browser and device shares them and full backups include them.
type telePreset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Channels []string `json:"channels"`
}

const (
	telePresetsKey = "telemetry-presets"
	maxTelePresets = 20
)

// handleGetPresets: presets is null until the user has saved any (the page then offers its old Custom set).
func (s *Server) handleGetPresets(w http.ResponseWriter, r *http.Request) {
	v, err := s.lib.GetSaved(telePresetsKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var list []telePreset
	if v != "" && json.Unmarshal([]byte(v), &list) != nil {
		list = nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": list})
}

func (s *Server) handlePutPresets(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Presets []telePreset `json:"presets"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil || in.Presets == nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	if len(in.Presets) > maxTelePresets {
		writeError(w, http.StatusBadRequest, "SetupMan keeps at most 20 presets of your own. Delete one first.")
		return
	}
	ids, names := map[string]bool{}, map[string]bool{"driver": true, "tyres": true, "brakes": true, "suspension": true}
	for i := range in.Presets {
		p := &in.Presets[i]
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" || len([]rune(p.Name)) > 30 {
			writeError(w, http.StatusBadRequest, "A preset name has 1 to 30 characters.")
			return
		}
		if low := strings.ToLower(p.Name); names[low] {
			writeError(w, http.StatusBadRequest, "There is already a preset named "+p.Name+".")
			return
		} else {
			names[low] = true
		}
		if p.ID == "" || len(p.ID) > 40 || ids[p.ID] || builtinPreset(p.ID) || len(p.Channels) > 200 {
			writeError(w, http.StatusBadRequest, msgBadRequest)
			return
		}
		ids[p.ID] = true
		if p.Channels == nil {
			p.Channels = []string{}
		}
	}
	b, err := json.Marshal(in.Presets)
	if err == nil {
		err = s.lib.SetSaved(telePresetsKey, string(b))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": in.Presets})
}

// builtinPreset: the ids of the ready-made sets (telemetry.js).
func builtinPreset(id string) bool {
	return id == "driver" || id == "tyres" || id == "brakes" || id == "suspension"
}

func telemetryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, history.ErrNotFound):
		writeError(w, http.StatusNotFound, "These laps are no longer in SetupMan's telemetry.")
	case errors.Is(err, library.ErrSetupMismatch):
		writeError(w, http.StatusBadRequest, "That setup is for another car. Choose a setup of this session's car.")
	case errors.Is(err, library.ErrTeleGone):
		writeError(w, http.StatusGone, "This session's MoTeC file is no longer in the game's telemetry folder.")
	case errors.Is(err, library.ErrBestTooFew):
		writeError(w, http.StatusUnprocessableEntity, "A realistic best lap needs at least two valid full laps with telemetry, driven with this setup version.")
	case errors.Is(err, library.ErrNoHistory):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// channelNames reads the channels asked for ("ch=SPEED,BRAKE"), each once, at most 40.
func channelNames(list string) []string {
	var names []string
	seen := map[string]bool{}
	for _, c := range strings.Split(list, ",") {
		if c = strings.TrimSpace(c); c != "" && len(names) < 40 && !seen[strings.ToUpper(c)] {
			seen[strings.ToUpper(c)] = true
			names = append(names, c)
		}
	}
	return names
}

func lapN(r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("n"))
	return n, err == nil && n >= 0
}

// handleTelemetry returns the telemetry overview of every game that has telemetry files.
func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"games": s.lib.TelemetryGames()})
}

// handleTelemetryFiles returns the sessions and laps of every car on one track (?track=), with
// each car's reference lap and setups to choose from.
func (s *Server) handleTelemetryFiles(w http.ResponseWriter, r *http.Request) {
	track := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("track")))
	if track == "" {
		writeError(w, http.StatusBadRequest, "track is missing")
		return
	}
	v, err := s.lib.TelemetryTrack(r.PathValue("game"), track)
	if errors.Is(err, history.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No telemetry for this track in SetupMan. Its files may have been removed from the game's MoTeC folder.")
		return
	}
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleTelemetryReindex(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.ReindexTelemetry(r.PathValue("game")); err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTelemetryFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, msgNoSession)
		return
	}
	session, _ := strconv.ParseInt(r.URL.Query().Get("session"), 10, 64) // one session of a file (D-188)
	d, err := s.lib.TelemetryFile(id, session)
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// handleTelemetryLap returns channels of one lap: ?ch=SPEED,THROTTLE (at most 40) and &map=1 for
// the track map.
func (s *Server) handleTelemetryLap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	n, okN := lapN(r)
	if !ok || !okN {
		writeError(w, http.StatusBadRequest, msgNoLap)
		return
	}
	d, err := s.lib.TelemetryLap(id, n, channelNames(r.URL.Query().Get("ch")), r.URL.Query().Get("map") == "1")
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// handleTelemetryBestLap returns the realistic best lap of a lap's session (all=1: of every session with its
// setup version, D-314) with the channels asked for, laid end to end like one lap.
func (s *Server) handleTelemetryBestLap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	n, okN := lapN(r)
	if !ok || !okN {
		writeError(w, http.StatusBadRequest, msgNoLap)
		return
	}
	q := r.URL.Query()
	v, d, err := s.lib.TelemetryBestLap(id, n, q.Get("all") == "1", q.Get("video") == "1", channelNames(q.Get("ch")), q.Get("map") == "1")
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"best": v, "lap": d})
}

// handleTelemetryStint returns the brakes over a session (D-170).
func (s *Server) handleTelemetryStint(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, msgNoSession)
		return
	}
	session, _ := strconv.ParseInt(r.URL.Query().Get("session"), 10, 64)
	st, err := s.lib.TelemetryStint(id, session)
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTelemetrySetup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var in struct {
		SetupID int64 `json:"setupId"`
	}
	if !ok || json.NewDecoder(r.Body).Decode(&in) != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	if err := s.lib.SetTelemetrySetup(id, in.SetupID); err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Deleting a session's telemetry files (issue #5): what it would do, and doing it.
func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	p, err := s.lib.TelemetryDeletePlan(id)
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteTelemetry(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var in struct {
		Files []string          `json:"files"`
		Keep  []library.TeleRef `json:"keep"`
	}
	if !ok || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil || len(in.Files) == 0 {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	n, err := s.lib.DeleteTelemetry(id, in.Files, in.Keep)
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"kept": n})
}

// handleTelemetryNote saves the note of a file, or of one lap when "lap" is given.
func (s *Server) handleTelemetryNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var in struct {
		Note string `json:"note"`
		Lap  *int   `json:"lap"`
	}
	if !ok || json.NewDecoder(r.Body).Decode(&in) != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	n := -1
	if in.Lap != nil && *in.Lap >= 0 {
		n = *in.Lap
	}
	if err := s.lib.SetTelemetryNote(id, n, in.Note); err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTelemetryReference(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	n, okN := lapN(r)
	var in struct {
		On   bool   `json:"on"`
		Best string `json:"best"` // "session" or "all": the lap's realistic best lap (D-314)
	}
	if !ok || !okN || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || in.Best != "" && in.Best != "session" && in.Best != "all" {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	var err error
	if in.Best != "" {
		err = s.lib.SetTelemetryBestReference(id, n, in.Best == "all", in.On)
	} else {
		err = s.lib.SetTelemetryReference(id, n, in.On)
	}
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSetupTelemetry(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, msgNoSetup)
		return
	}
	files, err := s.lib.TelemetryForSetup(id)
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) handleSessionTelemetry(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, msgNoSession)
		return
	}
	files, err := s.lib.TelemetryForSession(id)
	if err != nil {
		telemetryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, files)
}
