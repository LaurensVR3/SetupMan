package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A window may never open on the rig because somebody pressed a button on another device (R-60).
func TestOpenFolderOnlyHere(t *testing.T) {
	s, _ := newTest(t)
	r := httptest.NewRequest("POST", "/api/open-folder", strings.NewReader(`{"which":"recyclebin"}`))
	r.RemoteAddr = "192.168.1.20:5000"
	w := httptest.NewRecorder()
	s.handleOpenFolder(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("another device: %d %s", w.Code, w.Body)
	}
}
