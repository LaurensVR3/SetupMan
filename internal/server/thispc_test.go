package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestThisPCThroughNetworkName(t *testing.T) {
	old := openWindow
	opened := 0
	openWindow = func(string, string) error { opened++; return nil }
	defer func() { openWindow = old }()
	s, _ := newTest(t)
	cfg := s.store.Load()
	cfg.Network.Allow, cfg.Network.PIN, cfg.Network.Token, cfg.Network.HostName = true, "123456", "tok", "setupman.lan"
	s.store.Save(cfg)
	s.lib.Apply()
	do := func(method, url, from string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, strings.NewReader(`{"which":"recyclebin"}`))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = from
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	const proxy, here = "192.168.1.30:5000", "127.0.0.1:5000"
	pin := &http.Cookie{Name: pinCookie, Value: "tok"}
	for _, c := range [][2]string{{"http://setupman.lan", proxy}, {"http://setupman.lan", here}, {"http://192.168.1.10", "192.168.1.20:5000"}} {
		if w := do("POST", c[0]+"/api/this-pc", c[1], pin); w.Code != http.StatusForbidden {
			t.Errorf("a link for %v: %d", c, w.Code)
		}
	}
	w := do("POST", "http://127.0.0.1/api/this-pc", here)
	var out struct{ URL string }
	if json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 || !strings.HasPrefix(out.URL, "http://setupman.lan/api/this-pc/") {
		t.Fatal(w.Code, w.Body)
	}
	if w := do("GET", "http://setupman.lan/api/this-pc/guess", proxy); w.Code != http.StatusForbidden {
		t.Error("a guessed link:", w.Code)
	}
	w = do("GET", out.URL, proxy)
	ck := w.Result().Cookies()
	if w.Code != http.StatusSeeOther || len(ck) != 1 {
		t.Fatal(w.Code, w.Body, ck)
	}
	if w := do("GET", out.URL, proxy); w.Code != http.StatusForbidden {
		t.Error("used twice:", w.Code)
	}
	const open = "http://setupman.lan/api/open-folder"
	if w := do("POST", open, proxy, pin, ck[0]); w.Code != 200 || opened != 1 {
		t.Error("the marked browser:", w.Code, w.Body)
	}
	if w := do("POST", open, proxy, pin); w.Code != http.StatusForbidden {
		t.Error("another browser:", w.Code)
	}
	if w := do("POST", open, proxy, pin, &http.Cookie{Name: pcCookie, Value: "x"}); w.Code != http.StatusForbidden {
		t.Error("a made-up cookie:", w.Code)
	}
	if w := do("POST", "http://192.168.1.10/api/open-folder", "192.168.1.20:5000", pin, ck[0]); w.Code != http.StatusForbidden || opened != 1 {
		t.Error("by IP address:", w.Code, opened)
	}
	get := do("GET", "http://127.0.0.1/api/settings", here).Body.String()
	r := httptest.NewRequest("PUT", "http://127.0.0.1/api/settings", strings.NewReader(get))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = here
	put := httptest.NewRecorder()
	s.ServeHTTP(put, r)
	if put.Code != 200 {
		t.Fatal(put.Code, put.Body)
	}
	for _, b := range []string{get, put.Body.String()} {
		for _, secret := range []string{ck[0].Value, "123456", `"tok"`} {
			if strings.Contains(b, secret) {
				t.Error("the settings give away", secret)
			}
		}
	}
	if nw := s.store.Load().Network; nw.PIN != "123456" || nw.Token != "tok" || nw.PCToken != ck[0].Value {
		t.Errorf("saving the settings lost a secret: %+v", nw)
	}
}
