package server

// Lap video with OBS (spec D-287, D-288).

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"setupman/internal/input"
)

func (s *Server) registerVideo() {
	s.mux.HandleFunc("GET /api/video", s.handleVideoStatus)
	s.mux.HandleFunc("POST /api/video/test", s.handleVideoTest)
	s.mux.HandleFunc("POST /api/video/record", s.handleVideoRecord)
	s.mux.HandleFunc("POST /api/video/obs-settings", s.handleVideoFixOBS)
	s.mux.HandleFunc("POST /api/video/learn", s.handleVideoLearn)
	s.mux.HandleFunc("GET /api/video/obs-lists", s.handleVideoOBSLists)
	s.mux.HandleFunc("POST /api/video/game-setup", s.handleVideoGameSetup)
	s.mux.HandleFunc("POST /api/video/game-scene", s.handleVideoGameScene)
	s.mux.HandleFunc("GET /api/video/laps", s.handleLapVideos)
	s.mux.HandleFunc("PUT /api/video/laps/{id}/star", s.handleStarLapVideo)
	s.mux.HandleFunc("PUT /api/video/files/{id}/delay", s.handleVideoDelay)
	s.mux.HandleFunc("GET /api/video/files/{id}", s.handleVideoFile)
	s.mux.HandleFunc("GET /api/video/files/{id}/laps", s.handleVideoFileLaps)
}

func (s *Server) handleVideoStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.lib.VideoStatus())
}

// handleVideoTest connects to OBS now (Settings → Lap video → Test connection).
func (s *Server) handleVideoTest(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.VideoTest(); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.lib.VideoStatus())
}

// handleVideoRecord starts or stops a recording by hand (the web page, also from a phone, D-288).
func (s *Server) handleVideoRecord(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request could not be read.")
		return
	}
	if err := s.lib.VideoRecord(req.On); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.lib.VideoStatus())
}

// handleVideoFixOBS sets OBS's recording format to MP4 (the user confirmed it on the page).
func (s *Server) handleVideoFixOBS(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.VideoFixOBS(); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.lib.VideoStatus())
}

// handleLapVideos: GET /api/video/laps?ids=1,2,3 returns the video of each lap that has one.
func (s *Server) handleLapVideos(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	for _, p := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil && id > 0 && len(ids) < 50 {
			ids = append(ids, id)
		}
	}
	m, err := s.lib.LapVideos(ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := make([]any, 0, len(m))
	for _, v := range m {
		list = append(list, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"laps": list})
}

func (s *Server) handleStarLapVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var req struct {
		On bool `json:"on"`
	}
	if !ok || json.NewDecoder(r.Body).Decode(&req) != nil {
		writeError(w, http.StatusBadRequest, "The request could not be read.")
		return
	}
	if err := s.lib.StarLapVideo(id, req.On); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"starred": req.On})
}

func (s *Server) handleVideoDelay(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var req struct {
		Ms int `json:"ms"`
	}
	if !ok || json.NewDecoder(r.Body).Decode(&req) != nil {
		writeError(w, http.StatusBadRequest, "The request could not be read.")
		return
	}
	if err := s.lib.SetVideoDelay(id, req.Ms); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"delayMs": req.Ms})
}

// videoTypes are the containers served to the browser.
var videoTypes = map[string]string{".mp4": "video/mp4", ".mov": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mkv": "video/webm"}

// handleVideoFile plays a recording (with seeking: http.ServeContent answers range requests).
func (s *Server) handleVideoFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "No such video.")
		return
	}
	p, err := s.lib.VideoPath(id)
	ct := videoTypes[strings.ToLower(filepath.Ext(p))]
	if err != nil || ct == "" {
		writeError(w, http.StatusNotFound, "This video is not available (removed, or not finished yet).")
		return
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "The video file is no longer in the video folder.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", ct)
	// not kept in the browser's cache: two laps of one recording play from the same file, and
	// Chrome lets a second request for a cached file wait for the first one (the second lap froze)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// handleVideoLearn waits up to 10 seconds for a button on a wheel, button box or gamepad (Settings:
// Choose button). It only reports the button; the page saves it in the settings.
func (s *Server) handleVideoLearn(w http.ResponseWriter, r *http.Request) {
	b, err := s.lib.VideoLearn(10 * time.Second)
	if errors.Is(err, input.ErrNoPress) {
		writeError(w, http.StatusRequestTimeout, "No button was pressed within 10 seconds.")
		return
	}
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// handleVideoOBSLists returns OBS's scenes and sources for the game-only choices.
func (s *Server) handleVideoOBSLists(w http.ResponseWriter, r *http.Request) {
	lists, err := s.lib.VideoOBSLists()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, lists)
}

// handleVideoGameSetup adds SetupMan's Source Record filter to an OBS source (confirmed on the page).
func (s *Server) handleVideoGameSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Source) == "" {
		writeError(w, http.StatusBadRequest, "Choose the OBS source of the game first.")
		return
	}
	if err := s.lib.VideoSetupGame(req.Source); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	lists, _ := s.lib.VideoOBSLists()
	writeJSON(w, http.StatusOK, lists)
}

// handleVideoGameScene makes the game-only scene in OBS from one source (confirmed on the page, D-299).
func (s *Server) handleVideoGameScene(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Source) == "" {
		writeError(w, http.StatusBadRequest, "Choose the OBS source of the game first.")
		return
	}
	scene, err := s.lib.VideoMakeGameScene(req.Source)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	lists, _ := s.lib.VideoOBSLists()
	writeJSON(w, http.StatusOK, map[string]any{"scene": scene, "lists": lists})
}

// handleVideoFileLaps lists every lap placed in one recording (auto sync, D-296).
func (s *Server) handleVideoFileLaps(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "No such video.")
		return
	}
	laps, err := s.lib.FileLapVideos(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "No such video.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"laps": laps})
}
