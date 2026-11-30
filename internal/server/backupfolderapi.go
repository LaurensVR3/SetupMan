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
	writeJSON(w, http.StatusOK, map[string]any{"folder": st.Folder, "last": st.Last, "error": st.Error, "dir": s.Folder.Dir(), "backups": s.Folder.List()})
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
