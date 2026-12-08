// Package settings stores SetupMan's own settings in %APPDATA%\SetupMan\settings.json
// (never inside a setup folder). See spec D-33, D-36, D-37.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"setupman/internal/naming"
	"setupman/internal/testmode"
)

// Visibility of a game on the overview (spec D-31, D-37).
const (
	VisAuto = "auto" // show when installed
	VisShow = "show" // always show
	VisHide = "hide" // never show
)

// Game holds the per-game settings.
type Game struct {
	Visibility string `json:"visibility"`
	Folder     string `json:"folder"` // "" = use the detected folder
	// EnduranceMinutes: a stint longer than this counts as Endurance (spec D-67, D-69). 0 = default (45).
	EnduranceMinutes int `json:"enduranceMinutes"`
	// Target hot tyre pressures for pit stop advice, psi (D-124). 0 = default (27.0 dry, 30.0 wet).
	TyreTargetDry float64 `json:"tyreTargetDry,omitempty"`
	TyreTargetWet float64 `json:"tyreTargetWet,omitempty"`
	// PitStillSeconds: standing still planned per pit stop (tyres and fuel, no repairs) in Race prep
	// and the fuel calculator (D-192); 0 = the default, 30 s.
	PitStillSeconds float64 `json:"pitStillSeconds,omitempty"`
	// Managed: SetupMan may write to this game's setups folder (staging, D-73). Only switched on
	// through the "manage" action, which makes a backup first (D-74).
	Managed bool `json:"managed"`
	// ManagedFolder: the folder management was switched on for (and backed up). If the setups
	// folder changes, management is off until the user switches it on again (D-115).
	ManagedFolder string `json:"managedFolder,omitempty"`
	// TidyOnGameClose: move new in-game saves to the library when the game closes (D-80, optional).
	TidyOnGameClose bool `json:"tidyOnGameClose"`
	// AutoRename: give new in-game saves a tidy name (opt-in, original feature list; managed only).
	AutoRename bool `json:"autoRename"`
	// TelemetryFolder: where the game writes its own telemetry files (ACC: MoTeC, D-160); "" = the
	// folder SetupMan finds. SetupMan only reads it.
	TelemetryFolder string `json:"telemetryFolder,omitempty"`
	// ExtraLogOff: don't write SetupMan's extra telemetry log for this game (D-162; on by default).
	ExtraLogOff bool `json:"extraLogOff,omitempty"`
}

// ManagedFor tells whether SetupMan may write to folder: management is on, and was switched
// on for this very folder (D-115).
func (g Game) ManagedFor(folder string) bool {
	return g.Managed && folder != "" && g.ManagedFolder != "" &&
		strings.EqualFold(filepath.Clean(g.ManagedFolder), filepath.Clean(folder))
}

// Settings are all user settings.
type Settings struct {
	Theme         string          `json:"theme"`     // "system", "light" or "dark"
	Threshold     float64         `json:"threshold"` // near-identical threshold in %
	DownloadLogos bool            `json:"downloadLogos"`
	Games         map[string]Game `json:"games"`
	// History (spec D-53, D-61): how similar setups must be to link them in the history.
	HistoryThreshold float64 `json:"historyThreshold"`
	NameThreshold    float64 `json:"nameThreshold"`
	// Network (D-100): other computers on the local network may open SetupMan with a PIN.
	Network Network `json:"network"`
	// LFMID is the driver's Low Fuel Motorsport ID (digits), for their next race in Race prep (D-142).
	// "" = not set. Sent only to LFM.
	LFMID string `json:"lfmId,omitempty"`
	// Initials are the driver's own initials (e.g. "ABC"), put in front of the names SetupMan gives
	// new in-game saves (naming standard, D-144). "" = none.
	Initials string `json:"initials,omitempty"`
	// TempRules: how each author writes temperatures in setup names (D-146), by initials in upper
	// case; "*" = everyone else. Empty = the defaults (two numbers air then track, one number air).
	TempRules naming.TempRules `json:"tempRules,omitempty"`
	// MapTilerKey is the user's own free MapTiler key for sharp satellite photos in the 3D telemetry
	// view (D-190). The browser loads the photos from MapTiler directly; they are never stored.
	MapTilerKey string `json:"mapTilerKey,omitempty"`
	// Video: lap video recorded with OBS (D-287, D-288; off until the user enables it).
	Video Video `json:"video"`
}

// Video modes and pictures (D-287, D-288).
const (
	VideoAuto   = "auto"   // record from leaving the pits until back in the pits (or the session ends)
	VideoManual = "manual" // record only when started by hotkey, wheel button or the web page
	PictureOBS  = "obs"    // what OBS shows (its canvas, overlays included)
	PictureGame = "game"   // the game picture only
)

// Video is the lap video setting (D-287, D-288).
type Video struct {
	Enabled  bool   `json:"enabled"`
	Address  string `json:"address,omitempty"`  // OBS WebSocket server, "" = localhost:4455
	Password string `json:"password,omitempty"` // OBS WebSocket password
	Mode     string `json:"mode"`               // VideoAuto or VideoManual
	Picture  string `json:"picture"`            // PictureOBS or PictureGame
	// Folder is where the recordings go; "" = Videos\SetupMan.
	Folder string `json:"folder,omitempty"`
	// LimitGB: disk space the lap videos may use; over it the oldest laps no keep rule keeps go first.
	LimitGB int `json:"limitGB"`
	// Keep rules (each can be switched off); starred laps are always kept.
	KeepSessionBest bool `json:"keepSessionBest"` // the fastest lap of each session
	KeepPB          bool `json:"keepPB"`          // the all-time best lap per car and track
	KeepLast        int  `json:"keepLast"`        // the last N laps (0 = off)
	KeepRaces       bool `json:"keepRaces"`       // whole races
	// Start/stop controls (D-288): a keyboard hotkey such as "Ctrl+Alt+R", and a wheel or button box button.
	Hotkey string       `json:"hotkey,omitempty"`
	Button *VideoButton `json:"button,omitempty"`
	// DelayMs moves the video against the telemetry (+ = the picture comes later); for the user's
	// capture and encoder delay.
	DelayMs int `json:"delayMs,omitempty"`
	// Older versions (D-292, D-299): the user's own OBS source and scene for the game-only picture. Since D-301
	// SetupMan uses its own scene and game capture; GameSource only tells Set up where to remove the old filter.
	GameSource string `json:"gameSource,omitempty"`
	GameScene  string `json:"gameScene,omitempty"`
	// Timers: where the lap timer is on the picture, marked by the user for auto sync (D-306): by "game/car" (a dashboard
	// display differs per car), and by game id the latest one marked in that game (tried for cars not marked yet).
	Timers map[string]TimerArea `json:"timers,omitempty"`
}

// TimerArea is a part of the picture, in parts of its width and height (0 … 1).
type TimerArea struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Aspect float64 `json:"aspect"` // the picture's width / height when it was marked (another shape moves the HUD)
	// HUD: the timer is on the game's HUD, in the same place for every car; only such an area, kept under the
	// game's own key, is used for a car without its own (a dashboard timer differs per car, D-312)
	HUD bool `json:"hud,omitempty"`
}

// VideoButton is a button on a game controller (wheel, button box) chosen with "learn".
type VideoButton struct {
	Device string `json:"device"` // the device's name, as Windows reports it
	ID     string `json:"id"`     // the device's id (vendor and product), to find it again
	Button int    `json:"button"` // button number, from 1
}

// VideoDefaults are the lap video settings before the user changes them.
func VideoDefaults() Video {
	return Video{Mode: VideoAuto, Picture: PictureOBS, LimitGB: 100, KeepSessionBest: true, KeepPB: true, KeepLast: 5, KeepRaces: true}
}

// Network is access from other computers on the local network (spec D-100).
type Network struct {
	Allow bool   `json:"allow"`
	Port  int    `json:"port,omitempty"` // 0 = 8765; the --port option overrides it
	PIN   string `json:"pin,omitempty"`  // 6 digits, shown only on this PC
	// NoPIN: other devices on the network may use SetupMan without the PIN (opt-out, D-139). Off by
	// default: the PIN is required unless the user switches it off in Settings → Network.
	NoPIN bool   `json:"noPin,omitempty"`
	Token string `json:"token,omitempty"` // proves a browser entered the PIN; changes with the PIN
	// HostName is a name such as setupman.lan that a reverse proxy (e.g. Nginx Proxy Manager)
	// forwards to SetupMan (D-129). Empty = only IP addresses are accepted from other devices.
	HostName string `json:"hostName,omitempty"`
	// PCToken proves a browser on the PC SetupMan runs on, also through the network name (D-248).
	PCToken string `json:"pcToken,omitempty"`
}

// Defaults returns the settings used before the user changes anything.
func Defaults() Settings {
	return Settings{Theme: "system", Threshold: 95, DownloadLogos: true, Games: map[string]Game{},
		HistoryThreshold: 80, NameThreshold: 65, Video: VideoDefaults()}
}

// GameOrDefault returns the settings for one game.
func (s Settings) GameOrDefault(id string) Game {
	if g, ok := s.Games[id]; ok {
		return g
	}
	return Game{Visibility: VisAuto}
}

// Validate checks values coming from the UI.
func (s Settings) Validate() error {
	switch s.Theme {
	case "system", "light", "dark":
	default:
		return fmt.Errorf("unknown theme %q", s.Theme)
	}
	if s.Threshold < 50 || s.Threshold > 100 {
		return errors.New("threshold must be between 50 and 100")
	}
	if s.HistoryThreshold < 50 || s.HistoryThreshold > 100 || s.NameThreshold < 40 || s.NameThreshold > 100 {
		return errors.New("history thresholds must be between 50 and 100 (names: 40 and 100)")
	}
	if err := s.Video.Validate(); err != nil {
		return err
	}
	for id, g := range s.Games {
		switch g.Visibility {
		case VisAuto, VisShow, VisHide:
		default:
			return fmt.Errorf("game %s: unknown visibility %q", id, g.Visibility)
		}
		if g.EnduranceMinutes < 0 || g.EnduranceMinutes > 1440 {
			return fmt.Errorf("game %s: endurance stint length must be between 0 and 1440 minutes", id)
		}
		for _, v := range []float64{g.TyreTargetDry, g.TyreTargetWet} {
			if v != 0 && (v < 15 || v > 40) {
				return fmt.Errorf("game %s: target tyre pressures must be between 15 and 40 psi", id)
			}
		}
		if g.PitStillSeconds != 0 && (g.PitStillSeconds < 5 || g.PitStillSeconds > 300) {
			return fmt.Errorf("game %s: standing time at a pit stop must be between 5 and 300 seconds", id)
		}
	}
	return nil
}

// Validate checks the lap video settings.
func (v Video) Validate() error {
	switch v.Mode {
	case VideoAuto, VideoManual:
	default:
		return fmt.Errorf("video telemetry: unknown mode %q", v.Mode)
	}
	switch v.Picture {
	case PictureOBS, PictureGame:
	default:
		return fmt.Errorf("video telemetry: unknown picture %q", v.Picture)
	}
	if v.LimitGB < 1 || v.LimitGB > 100000 {
		return errors.New("video telemetry: the disk limit must be between 1 and 100000 GB")
	}
	if v.KeepLast < 0 || v.KeepLast > 1000 {
		return errors.New("video telemetry: the number of last laps kept must be between 0 and 1000")
	}
	if v.DelayMs < -5000 || v.DelayMs > 5000 {
		return errors.New("video telemetry: the video delay must be between -5000 and 5000 ms")
	}
	for id, a := range v.Timers {
		if a.W <= 0 || a.H <= 0 || a.X < 0 || a.Y < 0 || a.X+a.W > 1.0001 || a.Y+a.H > 1.0001 || a.Aspect <= 0 {
			return fmt.Errorf("video telemetry: the lap timer area of %s is not on the picture", id)
		}
	}
	if strings.ContainsAny(v.Address, " /\\") {
		return errors.New("video telemetry: the OBS address must look like localhost:4455")
	}
	return nil
}

// Store reads and writes the settings file.
type Store struct {
	mu   sync.Mutex
	path string
}

// NewStore uses the given file path.
func NewStore(path string) *Store { return &Store{path: path} }

// DefaultPath returns %APPDATA%\SetupMan\settings.json (or the OS equivalent).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "SetupMan", "settings.json"), nil
}

// Load returns the saved settings, filling in defaults. A missing or damaged file gives defaults.
func (s *Store) Load() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Defaults()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return st
	}
	var raw struct {
		Settings
		Folder string `json:"folder"` // Phase 1 setting: the last scanned (ACC) folder
	}
	raw.Settings = st
	if json.Unmarshal(b, &raw) != nil {
		s.keepDamaged(b)
		return Defaults()
	}
	st = raw.Settings
	if st.Games == nil {
		st.Games = map[string]Game{}
	}
	// Migrate Phase 1: a scanned folder becomes ACC's folder, shown on the overview.
	if _, ok := st.Games["acc"]; !ok && raw.Folder != "" {
		st.Games["acc"] = Game{Visibility: VisShow, Folder: raw.Folder}
	}
	if st.Validate() != nil {
		s.keepDamaged(b)
		return Defaults()
	}
	return insideTestFolder(st)
}

// keepDamaged keeps settings that can't be used next to the file, before the next save replaces them.
func (s *Store) keepDamaged(b []byte) {
	p := s.path + ".damaged"
	if have, err := os.ReadFile(p); len(b) > 0 && (err != nil || !bytes.Equal(have, b)) {
		_ = os.WriteFile(p, b, 0o600)
	}
}

// insideTestFolder drops, in a test run (D-207), every folder outside the test folder, e.g. from a
// copied settings file or a restored full backup. Normal use: nothing changes.
func insideTestFolder(st Settings) Settings {
	for id, g := range st.Games {
		if !testmode.Allowed(g.Folder) {
			g.Folder = ""
		}
		if !testmode.Allowed(g.TelemetryFolder) {
			g.TelemetryFolder = ""
		}
		if !testmode.Allowed(g.ManagedFolder) {
			g.Managed, g.ManagedFolder = false, ""
		}
		st.Games[id] = g
	}
	if !testmode.Allowed(st.Video.Folder) {
		st.Video.Folder = ""
	}
	return st
}

// Save validates and writes the settings.
func (s *Store) Save(st Settings) error {
	if err := st.Validate(); err != nil {
		return err
	}
	for _, g := range st.Games {
		if !testmode.Allowed(g.Folder) || !testmode.Allowed(g.TelemetryFolder) {
			return testmode.ErrOutside
		}
	}
	if st.Video.Folder != "" && !testmode.Allowed(st.Video.Folder) {
		return testmode.ErrOutside
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	// Write to a temp file first so a crash never leaves a half-written settings file.
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
