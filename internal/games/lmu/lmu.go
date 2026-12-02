// Package lmu supports Le Mans Ultimate (D-263): setups are rFactor 2 style .svm text files in
// <install>\UserData\player\Settings\<track>\<name>.svm, with the car named inside the file.
package lmu

import (
	"path/filepath"
	"strings"

	"setupman/internal/game"
	"setupman/internal/games/gamekit"
	"setupman/internal/setup"
)

// SteamAppID is Le Mans Ultimate's Steam application id.
const SteamAppID = "2399420"

// Game is the LMU implementation of game.Game.
type Game struct{}

// New creates the LMU game. Live data comes later (D-263 step 2): the program name must first be read in
// Task Manager while the game runs (R-14).
func New() *Game { return &Game{} }

func (g *Game) ID() string       { return "lmu" }
func (g *Game) Name() string     { return "Le Mans Ultimate" }
func (g *Game) Short() string    { return "LMU" }
func (g *Game) SetupExt() string { return ".svm" }

// TrackFoldersOnly: LMU keeps setups in <track>/<file>; the car is named inside the file.
func (g *Game) TrackFoldersOnly() bool { return true }

// SteamApp: the game's id on Steam (logo).
func (g *Game) SteamApp() string { return SteamAppID }

// Detect looks for LMU via Steam; its setups are in the game's own folder.
func (g *Game) Detect() game.Detection {
	var d game.Detection
	installed, dir := gamekit.SteamGame(SteamAppID)
	d.Installed = installed
	if dir != "" {
		if f := filepath.Join(dir, "UserData", "player", "Settings"); gamekit.IsDir(f) {
			d.Folder, d.Installed = f, true
		}
	}
	return d
}

// ParseSetup turns stored file content back into comparable fields.
func (g *Game) ParseSetup(content []byte) ([]setup.Field, error) { return Parse(content) }

// Scan reads an LMU Settings folder (read-only).
func (g *Game) Scan(folder string) (*game.Scan, error) {
	lay := gamekit.TrackLayout{
		Layout: gamekit.Layout{
			Ext:   ".svm",
			Parse: Parse,
			Car:   g.car,
			Track: gamekit.Words,
			Hint:  `No setups found. Choose the folder that contains the track folders (normally <Steam library>\steamapps\common\Le Mans Ultimate\UserData\player\Settings).`,
		},
		CarOf: carClass,
	}
	return lay.Scan(folder)
}

// car gives the readable name from the file's VehicleClassSetting, e.g. "Porsche_963 Hypercar":
// the car is the first part, the class the last.
func (g *Game) car(id string) game.Car {
	parts := strings.Fields(id)
	c := game.Car{Name: id, Class: "Cars"}
	if len(parts) > 0 {
		c.Name = gamekit.Words(parts[0])
	}
	if len(parts) > 1 {
		c.Class = parts[len(parts)-1]
	}
	c.Brand = strings.Fields(c.Name + " ?")[0]
	return c
}

// CarInfo and TrackName give readable names for telemetry of cars and tracks without setups.
func (g *Game) CarInfo(id string) (name, brand, class string) {
	c := g.car(id)
	return c.Name, c.Brand, c.Class
}

// TrackName returns the track's readable name.
func (g *Game) TrackName(id string) string { return gamekit.Words(id) }
