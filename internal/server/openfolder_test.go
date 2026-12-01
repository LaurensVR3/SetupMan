package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A window may never open on the rig because somebody pressed a button on another device (R-60).
func TestOpenFolderOnlyHere(t *testing.T) {
	old := openWindow
	openWindow = func(string, string) error { t.Error("a window was opened"); return nil }
	defer func() { openWindow = old }()
	s, _ := newTest(t)
	st := s.lib.Settings()
	st.Network.HostName = "setupman.example"
	if err := s.store.Save(st); err != nil {
		t.Fatal(err)
	}
	s.lib.Apply()
	for _, c := range []struct{ from, host string }{
		{"192.168.1.20:5000", "192.168.1.10:8765"}, // another device
		{"[fe80::1]:5000", "192.168.1.10:8765"},
		{"192.168.1.30:5000", "setupman.example"}, // through a proxy on another PC
		{"127.0.0.1:5000", "setupman.example"},    // through a proxy on this PC
	} {
		for _, which := range []string{"recyclebin", "backup", "full", "log", "acc", ""} {
			r := httptest.NewRequest("POST", "/api/open-folder", strings.NewReader(`{"which":"`+which+`"}`))
			r.RemoteAddr, r.Host = c.from, c.host
			w := httptest.NewRecorder()
			s.handleOpenFolder(w, r)
			if w.Code != http.StatusForbidden {
				t.Errorf("%v %q: %d %s", c, which, w.Code, w.Body)
			}
		}
	}
}
