package server

// Data packs (spec D-201): create one (preview, then save and download), open one someone sent
// (inspect, then import), list and remove imported packs. Files being made or opened wait in a
// temporary folder for at most an hour.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"setupman/internal/datapack"
	"setupman/internal/library"
)

// maxPackUpload limits a pack someone opens (a pack is a few MB per lap).
const maxPackUpload = datapack.MaxSize

const packTempLife = time.Hour

type packTemp struct {
	path, name string
	made       time.Time
}

// packTemps holds packs made for download and packs opened for import, by token.
type packTemps struct {
	mu    sync.Mutex
	files map[string]packTemp
}

func (p *packTemps) add(path, name string) string {
	b := make([]byte, 16)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clean()
	p.files[tok] = packTemp{path: path, name: name, made: time.Now()}
	return tok
}

func (p *packTemps) take(tok string) (packTemp, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clean()
	t, ok := p.files[tok]
	return t, ok
}

func (p *packTemps) drop(tok string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t, ok := p.files[tok]; ok {
		os.Remove(t.path)
		delete(p.files, tok)
	}
}

// clean removes files older than an hour (called with mu held).
func (p *packTemps) clean() {
	for tok, t := range p.files {
		if time.Since(t.made) > packTempLife {
			os.Remove(t.path)
			delete(p.files, tok)
		}
	}
}

func packTempDir() string { return filepath.Join(os.TempDir(), "SetupMan packs") }

// cleanPackTemps removes what an earlier run left behind (it was stopped or crashed).
func cleanPackTemps(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, "pack-*.zip"))
	for _, p := range old {
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() && time.Since(st.ModTime()) > packTempLife {
			os.Remove(p)
		}
	}
}

func packTempFile() (*os.File, error) {
	dir := packTempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, "pack-*.zip")
}

func (s *Server) registerDataPacks() {
	s.packs = &packTemps{files: map[string]packTemp{}}
	cleanPackTemps(packTempDir())
	s.mux.HandleFunc("POST /api/datapacks/preview", s.handlePackPreview)
	s.mux.HandleFunc("POST /api/datapacks", s.handlePackCreate)
	s.mux.HandleFunc("GET /api/datapacks/download/{token}", s.handlePackDownload)
	s.mux.HandleFunc("POST /api/datapacks/inspect", s.handlePackInspect)
	s.mux.HandleFunc("POST /api/datapacks/import", s.handlePackImport)
	s.mux.HandleFunc("GET /api/datapacks", s.handlePackList)
	s.mux.HandleFunc("GET /api/pack-sources", s.handlePackSources)
	s.mux.HandleFunc("GET /api/pack-laps/{game}", s.handlePackLaps)
	s.mux.HandleFunc("GET /api/pack-defs", s.handlePackDefs)
	s.mux.HandleFunc("POST /api/pack-defs", s.handleSavePackDef)
	s.mux.HandleFunc("GET /api/pack-defs/{id}", s.handlePackDef)
	s.mux.HandleFunc("PUT /api/pack-defs/{id}", s.handleSavePackDef)
	s.mux.HandleFunc("DELETE /api/pack-defs/{id}", s.handleDeletePackDef)
	s.mux.HandleFunc("DELETE /api/datapacks/{id}", s.handlePackRemove)
}

// packRequest is a request with the saved pack it belongs to ("" = none).
type packRequest struct {
	library.PackRequest
	DefID string `json:"defId"`
}

func readPackRequest(w http.ResponseWriter, r *http.Request) (packRequest, bool) {
	var req packRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return req, false
	}
	return req, true
}

func (s *Server) handlePackPreview(w http.ResponseWriter, r *http.Request) {
	req, ok := readPackRequest(w, r)
	if !ok {
		return
	}
	p, err := s.lib.PreviewPackDef(req.DefID, req.PackRequest)
	if err != nil {
		historyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handlePackCreate makes the pack and returns a token to download it with.
func (s *Server) handlePackCreate(w http.ResponseWriter, r *http.Request) {
	req, ok := readPackRequest(w, r)
	if !ok {
		return
	}
	f, err := packTempFile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var items []library.PackItem
	if req.DefID != "" { // before writing: a new version meanwhile shows as changed next time
		items, _ = s.lib.PackItems(req.PackRequest)
	}
	name, err := s.lib.WritePack(req.PackRequest, f)
	size, _ := f.Seek(0, io.SeekCurrent)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		historyError(w, err)
		return
	}
	if req.DefID != "" {
		if err := s.lib.NotePackExport(req.DefID, items); err != nil {
			log.Printf("data pack: the export could not be noted: %v", err)
		}
	}
	tok := s.packs.add(f.Name(), name)
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "name": name, "bytes": size})
}

func (s *Server) handlePackDownload(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	t, ok := s.packs.take(tok)
	if !ok {
		writeError(w, http.StatusNotFound, "This data pack has expired. Export it again.")
		return
	}
	f, err := os.Open(t.path)
	if err != nil {
		writeError(w, http.StatusNotFound, "This data pack has expired. Export it again.")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(t.name))
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	io.Copy(w, f)
}

// handlePackInspect takes an uploaded pack (the ZIP as the request body) and says what is in it.
func (s *Server) handlePackInspect(w http.ResponseWriter, r *http.Request) {
	f, err := packTempFile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxPackUpload))
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		writeError(w, http.StatusBadRequest, fmt.Sprintf("The file could not be received (at most %d GB).", maxPackUpload>>30))
		return
	}
	c, err := s.lib.InspectPack(f, n)
	f.Close()
	if err != nil {
		os.Remove(f.Name())
		status := http.StatusBadRequest
		if errors.Is(err, datapack.ErrNotPack) {
			status = http.StatusUnsupportedMediaType // the page then tries it as a ZIP of setups
		}
		writeError(w, status, err.Error())
		return
	}
	tok := s.packs.add(f.Name(), "")
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "pack": c})
}

func (s *Server) handlePackImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
		Stage bool   `json:"stage"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	t, ok := s.packs.take(in.Token)
	if !ok {
		writeError(w, http.StatusNotFound, "This data pack has expired. Import it again.")
		return
	}
	f, err := os.Open(t.path)
	if err != nil {
		writeError(w, http.StatusNotFound, "This data pack has expired. Import it again.")
		return
	}
	st, _ := f.Stat()
	res, err := s.lib.ImportPack(f, st.Size(), in.Stage)
	f.Close()
	if err != nil {
		historyError(w, err)
		return
	}
	s.packs.drop(in.Token)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePackList(w http.ResponseWriter, r *http.Request) {
	list, err := s.lib.Packs()
	if err != nil {
		historyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handlePackRemove(w http.ResponseWriter, r *http.Request) {
	res, err := s.lib.RemovePack(r.PathValue("id"))
	if err != nil {
		historyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// Saved data packs (Q-DP5, Q-FB2).
func (s *Server) handlePackSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.lib.PackSources()
	if err != nil {
		historyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handlePackLaps lists the user's own laps with telemetry of one game, newest first (D-304).
func (s *Server) handlePackLaps(w http.ResponseWriter, r *http.Request) {
	laps, err := s.lib.PackLaps(r.PathValue("game"))
	if err != nil {
		historyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, laps)
}

func (s *Server) handlePackDefs(w http.ResponseWriter, r *http.Request) {
	list, err := s.lib.PackDefs()
	if err != nil {
		historyError(w, err)
		return
	}
	for i := range list {
		list[i].Items = nil // only needed to compare
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handlePackDef(w http.ResponseWriter, r *http.Request) {
	d, err := s.lib.PackDef(r.PathValue("id"))
	if err != nil {
		historyError(w, err)
		return
	}
	d.Items = nil
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleSavePackDef(w http.ResponseWriter, r *http.Request) {
	var d library.PackDef
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&d); err != nil {
		writeError(w, http.StatusBadRequest, msgBadRequest)
		return
	}
	d.ID = r.PathValue("id")
	res, err := s.lib.SavePackDef(d)
	if err != nil {
		historyError(w, err)
		return
	}
	res.Items = nil
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeletePackDef(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.DeletePackDef(r.PathValue("id")); err != nil {
		historyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
