package logos

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGetDownloadsOnceAndCaches(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		if !strings.HasSuffix(r.URL.Path, "/BMW.svg") {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	}))
	defer srv.Close()

	s := New(t.TempDir())
	s.baseURL = srv.URL + "/"

	if _, _, err := s.Get("BMW", false); !errors.Is(err, ErrNoLogo) {
		t.Errorf("no download allowed: err = %v", err)
	}
	path, ct, err := s.Get("BMW", true)
	if err != nil || ct != "image/svg+xml" {
		t.Fatalf("get: %v %q", err, ct)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "<svg") {
		t.Error("cached file wrong")
	}
	s.Get("BMW", true)
	if hits.Load() != 1 {
		t.Errorf("downloaded %d times, want 1", hits.Load())
	}

	// Failures are remembered: a second try does not hit the server again.
	if _, _, err := s.Get("Audi", true); !errors.Is(err, ErrNoLogo) {
		t.Errorf("404 should give ErrNoLogo: %v", err)
	}
	before := hits.Load()
	s.Get("Audi", true)
	if hits.Load() != before {
		t.Error("failed brand fetched again")
	}

	if _, _, err := s.Get("Ginetta", true); !errors.Is(err, ErrNoLogo) {
		t.Error("brand without a source should give ErrNoLogo")
	}
}

// A game without a Commons logo shows Steam's own copy, kept once it was found.
func TestGameLogoFromSteam(t *testing.T) {
	s := New(t.TempDir())
	src := t.TempDir() + "/logo.png"
	s.Local = func(game string) string {
		if game == "ace" {
			return src
		}
		return ""
	}
	if _, _, err := s.Get("game:ace", true); !errors.Is(err, ErrNoLogo) {
		t.Error("no file yet:", err)
	}
	os.WriteFile(src, []byte("<html>"), 0o644)
	if _, _, err := s.Get("game:ace", true); !errors.Is(err, ErrNoLogo) {
		t.Error("not a picture:", err)
	}
	os.WriteFile(src, []byte("\x89PNG\r\n\x1a\n..."), 0o644)
	p, ct, err := s.Get("game:ace", false)
	if err != nil || ct != "image/png" {
		t.Fatal(p, ct, err)
	}
	os.Remove(src)
	if _, _, err := s.Get("game:ace", false); err != nil {
		t.Error("gone with Steam's copy:", err)
	}
	if _, _, err := s.Get("game:lmu", true); !errors.Is(err, ErrNoLogo) {
		t.Error(err)
	}
}

// A game in neither Commons nor Steam (iRacing bought outside Steam) gets the maker's own download,
// only with downloads on; Steam's copy still comes first (D-285).
func TestGameLogoOfficial(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`<?xml version="1.0"?><svg viewBox="0 0 10 2"></svg>`))
	}))
	defer srv.Close()
	old := officialFiles["game:iracing"]
	officialFiles["game:iracing"] = srv.URL + "/iracing-logo-white.svg"
	defer func() { officialFiles["game:iracing"] = old }()

	s := New(t.TempDir())
	if _, _, err := s.Get("game:iracing", false); !errors.Is(err, ErrNoLogo) {
		t.Error("downloads off:", err)
	}
	p, ct, err := s.Get("game:iracing", true)
	if err != nil || ct != "image/svg+xml" || !strings.HasSuffix(p, ".svg") {
		t.Fatal(p, ct, err)
	}
	if _, _, err := s.Get("game:iracing", false); err != nil || calls != 1 {
		t.Error("kept once downloaded:", err, calls)
	}
	steam := t.TempDir() + "/logo.png"
	os.WriteFile(steam, []byte("\x89PNG\r\n\x1a\n..."), 0o644)
	s2 := New(t.TempDir())
	s2.Local = func(string) string { return steam }
	if _, ct, err := s2.Get("game:iracing", true); err != nil || ct != "image/png" || calls != 1 {
		t.Error("Steam's copy first:", ct, err, calls)
	}
}
