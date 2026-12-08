//go:build !windows

package gamekit

import "time"

// The games only run on Windows; elsewhere nothing is found.

func SteamLibraries() []string               { return nil }
func SteamDir() string                       { return "" }
func Documents() string                      { return "" }
func SavedGames() string                     { return "" }
func LocalAppData() string                   { return "" }
func Videos() string                         { return "" }
func processNames() (map[string]bool, error) { return map[string]bool{}, nil }

func StartedAt(exes ...string) (time.Time, bool) { return time.Time{}, false }

func WindowOf(hwnd uintptr, exes ...string) bool { return false }

// Window is a program's top-level window (D-301).
type Window struct {
	Title, Class, Exe string
	W, H              int
}

func MainWindow(exes ...string) (Window, bool) { return Window{}, false }
