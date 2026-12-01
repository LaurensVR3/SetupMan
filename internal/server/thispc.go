package server

// A browser on the PC SetupMan runs on, that opens SetupMan through the network name (D-248): the request then comes
// from a proxy and looks like any other device. On the PC's own address the user asks for a one-time link; opening it
// through the network name marks that browser. Nothing a proxy or another device sends is trusted.

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const pcCookie = "setupman_pc"

var pcCode struct {
	sync.Mutex
	code  string
	until time.Time
}

func randomHex() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// handleThisPCLink gives the one-time link, only on this PC's own address.
func (s *Server) handleThisPCLink(w http.ResponseWriter, r *http.Request) {
	nw := s.lib.Settings().Network
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if nw.HostName == "" || !isLoopback(r.RemoteAddr) || strings.EqualFold(host, nw.HostName) {
		writeError(w, http.StatusForbidden, "Open SetupMan on the PC it runs on, through http://"+LocalName+", and set a network name first.")
		return
	}
	pcCode.Lock()
	pcCode.code, pcCode.until = randomHex(), time.Now().Add(2*time.Minute)
	code := pcCode.code
	pcCode.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"url": "http://" + nw.HostName + "/api/this-pc/" + code})
}

// handleThisPC marks the browser that opens the link.
func (s *Server) handleThisPC(w http.ResponseWriter, r *http.Request) {
	pcCode.Lock()
	ok := pcCode.code != "" && time.Now().Before(pcCode.until) && r.PathValue("code") == pcCode.code
	if ok {
		pcCode.code = ""
	}
	pcCode.Unlock()
	if !ok {
		http.Error(w, "This link was used or is too old. Ask for a new one in Settings, Network, on the PC SetupMan runs on.", http.StatusForbidden)
		return
	}
	st := s.store.Load()
	if st.Network.PCToken == "" {
		st.Network.PCToken = randomHex()
		if err := s.store.Save(st); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.lib.Apply()
	}
	http.SetCookie(w, &http.Cookie{Name: pcCookie, Value: st.Network.PCToken, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/#/settings?tab=network", http.StatusSeeOther)
}
