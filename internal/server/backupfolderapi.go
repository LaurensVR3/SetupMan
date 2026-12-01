package server

// The backup folder (spec D-224): where, what is in it, back up now, restore.

import (
	"encoding/json"
	"errors"
	"net/http"

	"setupman/internal/fullbackup"
)

func (s *Server) registerBackupFolder() {
	s.mux.HandleFunc("GET /api/backup-folder", s.handleBackupFolder)
	s.mux.HandleFunc("POST /api/backup-folder", s.handleBackupFolderSet)
	s.mux.HandleFunc("POST /api/backup-folder/run", s.handleBackupFolderRun)
	s.mux.HandleFunc("POST /api/backup-folder/telemetry", s.handleBackupFolderTelemetry)
	s.mux.HandleFunc("GET /api/backup-folder/telemetry/{game}/restore", s.handleTelemetryRestore)
	s.mux.HandleFunc("POST /api/backup-folder/telemetry/{game}/restore", s.handleTelemetryRestore)
	s.mux.HandleFunc("POST /api/backup-folder/{id}/prepare", s.handleBackupFolderPrepare)
}

func (s *Server) backupFolderReady(w http.ResponseWriter) bool {
	if s.Folder == nil {
		writeError(w, http.StatusNotFound, "The backup folder is not available.")
		return false
	}
	return true
}

func (s *Server) handleBackupFolder(w http.ResponseWriter, r *http.Request) {
	if !s.backupFolderReady(w) {
		return
	}
	st := s.Folder.Load()
	writeJSON(w, http.StatusOK, map[string]any{"folder": st.Folder, "last": st.Last, "error": st.Error, "dir": s.Folder.Dir(), "backups": s.Folder.List(),
		"games": s.Folder.Games(), "progress": s.Folder.Progress()})
}

// handleTelemetryRestore tells what a restore of a game's telemetry would put back (GET), or does it (POST; D-240).
func (s *Server) handleTelemetryRestore(w http.ResponseWriter, r *http.Request) {
	if !s.backupFolderReady(w) {
		return
	}
	game := r.PathValue("game")
	if r.Method == http.MethodGet {
		p, err := s.Folder.PlanRestore(game)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, p)
		return
	}
	if err := s.Folder.StartRestore(game); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.handleBackupFolder(w, r)
}

// handleBackupFolderTelemetry switches the copying of a game's telemetry files on or off (D-235).
func (s *Server) handleBackupFolderTelemetry(w http.ResponseWriter, r *http.Request) {
	if !s.backupFolderReady(w) {
		return
	}
	var in struct {
		Game string `json:"game"`
		On   bool   `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	if err := s.Folder.SetTelemetry(in.Game, in.On); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.On {
		go s.Folder.CopyTelemetry()
	}
	s.handleBackupFolder(w, r)
}

func (s *Server) handleBackupFolderSet(w http.ResponseWriter, r *http.Request) {
	if !s.backupFolderReady(w) {
		return
	}
	var in struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	if err := s.Folder.SetFolder(in.Folder); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleBackupFolder(w, r)
}

func (s *Server) handleBackupFolderRun(w http.ResponseWriter, r *http.Request) {
	if !s.backupFolderReady(w) {
		return
	}
	if _, err := s.Folder.Run(false); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	go s.Folder.CopyTelemetry() // can take long; the page shows how far it is
	s.handleBackupFolder(w, r)
}

// handleBackupFolderPrepare makes an ordinary full backup of one in the folder; the page then asks to restore it.
func (s *Server) handleBackupFolderPrepare(w http.ResponseWriter, r *http.Request) {
	if !s.backupFolderReady(w) {
		return
	}
	sum, missing, err := s.Folder.Prepare(r.PathValue("id"))
	if errors.Is(err, fullbackup.ErrNotFound) {
		writeError(w, http.StatusNotFound, "This backup is no longer in the backup folder.")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backup": sum, "missing": missing})
}
