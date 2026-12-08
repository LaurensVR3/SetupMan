// Package ace supports Assetto Corsa EVO: setups are .carsetup files (protobuf) in
// Saved Games\ACE\Car Setups\<car name>\<track name>\<name>.carsetup.
package ace

import (
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"setupman/internal/game"
	"setupman/internal/games/acc"
	"setupman/internal/games/gamekit"
	"setupman/internal/setup"
)

// SteamAppID is AC EVO's Steam application id.
const SteamAppID = "3058630"

// Game is the AC EVO implementation of game.Game.
type Game struct {
	live         *acc.Live
	liveMu       sync.Mutex
	readErr      string      // the last error reading the pages, other than none being there (logged once)
	badReads     int         // reads in a row that don't fit the layout (check.go)
	badLayout    string      // why the pages don't fit SetupMan's layout (a game update, D-279); "" = they fit
	teleWarned   atomic.Bool // a MoTeC file with an unknown name was logged
	namesMu      sync.Mutex
	namesAt      time.Time
	cars, tracks []string
}

// exe is AC EVO's program, confirmed by the user (Q-G2, Q-PA3).
const exe = "AssettoCorsaEVO.exe"

// New creates the AC EVO game.
func New() *Game {
	g := &Game{}
	g.live = acc.NewLive(g.read, exe)
	return g
}

func (g *Game) ID() string       { return "ace" }
func (g *Game) Name() string     { return "Assetto Corsa EVO" }
func (g *Game) Short() string    { return "AC EVO" }
func (g *Game) SetupExt() string { return ".carsetup" }

// Live reports whether the player is driving (D-215).
func (g *Game) Live() game.LiveState { return g.live.Live() }

// Detect looks for AC EVO via Steam and for its setups folder in Saved Games.
func (g *Game) Detect() game.Detection {
	var d game.Detection
	d.Installed, _ = gamekit.SteamGame(SteamAppID)
	if sg := gamekit.SavedGames(); sg != "" {
		if f := filepath.Join(sg, "ACE", "Car Setups"); gamekit.IsDir(f) {
			d.Folder, d.Installed = f, true
		}
	}
	return d
}

// ParseSetup turns stored file content back into comparable fields.
func (g *Game) ParseSetup(content []byte) ([]setup.Field, error) { return Parse(content) }

// Scan reads an AC EVO setups folder (read-only).
func (g *Game) Scan(folder string) (*game.Scan, error) {
	lay := gamekit.Layout{
		Ext:   ".carsetup",
		Parse: Parse,
		Car:   carInfo,
		Track: func(f string) string { return f }, // AC EVO already uses readable folder names
		Hint:  `No setups found. Choose the folder that contains the car folders (normally Saved Games\ACE\Car Setups).`,
	}
	scan, err := lay.Scan(folder)
	if err != nil {
		return nil, err
	}
	for _, c := range scan.Cars {
		for _, t := range c.Tracks {
			for _, s := range t.Setups {
				if g.GameName(s.Name) != s.Name {
					scan.Warnings = append(scan.Warnings, game.Issue{RelPath: s.RelPath, Reason: "AC EVO can't load a setup with a dot in its name. Rename it, for example to " + g.GameName(s.Name) + "."})
				}
			}
		}
	}
	return scan, nil
}

// GameName: AC EVO takes everything after the first dot of a setup's name for the file extension: "ABC 0.9.1 test"
// is listed as "ABC 0" and can't be loaded (seen 2026-11-30, D-231). A dot between numbers becomes a dash
// (read back as a version, see naming), other dots go.
func (g *Game) GameName(name string) string {
	var b strings.Builder
	rs := []rune(name)
	digit := func(i int) bool { return i >= 0 && i < len(rs) && rs[i] >= '0' && rs[i] <= '9' }
	for i, r := range rs {
		switch {
		case r != '.':
			b.WriteRune(r)
		case digit(i-1) && digit(i+1):
			b.WriteByte('-')
		}
	}
	if out := strings.TrimSpace(b.String()); out != "" {
		return out
	}
	return "Setup"
}

// carInfo: AC EVO's folders are the readable car names, e.g. "Ferrari 296 GT3".
func carInfo(folder string) game.Car {
	c := game.Car{Name: folder, Brand: strings.Fields(folder + " ?")[0], Class: "Cars"}
	up := " " + strings.ToUpper(folder) + " "
	for _, cl := range []string{"GT2", "GT3", "GT4", "TCR", "LMP2", "LMP3", "LMH", "LMDH"} {
		if strings.Contains(up, " "+cl+" ") {
			c.Class = cl
			return c
		}
	}
	if strings.Contains(up, " CUP ") {
		c.Class = "Cup"
	}
	return c
}

// SteamApp: the game's id on Steam (logo).
func (g *Game) SteamApp() string { return SteamAppID }

// Programs are the game's program file names (lap video's game capture, D-301).
func (g *Game) Programs() []string { return []string{exe} }
