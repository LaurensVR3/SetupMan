package game

import (
	"strings"

	"setupman/internal/setup"
)

// Optional properties of a game. Games that don't implement them get the defaults below
// (the ACC behaviour).

// Shorter gives the short name used in buttons and messages, e.g. "AC EVO" ("Show in AC EVO").
type Shorter interface{ Short() string }

// SetupFiles is implemented by games whose setup files are not .json, e.g. ".ini" (AC).
type SetupFiles interface{ SetupExt() string }

// ReadOnly is implemented by games whose setups SetupMan can only read, never write, e.g. because
// the game keeps all setups in one save file (AC Rally). The reason is shown to the user.
type ReadOnly interface{ ReadOnlyReason() string }

// SaveWriter is implemented by games that keep all setups in one save file which SetupMan may change,
// one setup at a time, on the user's button and after a backup (AC Rally, Q-PA2). Everything else
// about the game stays read-only.
type SaveWriter interface {
	SaveFileName() string
	// ReplaceInSave returns the save file with the setup old replaced by changed, or an error when that
	// can't be done safely.
	ReplaceInSave(save, old, changed []byte) ([]byte, error)
}

// NameRule is implemented by games that can't load every file name Windows allows (AC EVO, D-231).
type NameRule interface {
	// GameName returns the name changed so that the game can load it (the same name when it can).
	GameName(name string) string
}

// SafeName returns a setup name the game can load.
func SafeName(g Game, name string) string {
	if r, ok := g.(NameRule); ok && name != "" { // no name stays no name ("change this setup", "no suggestion")
		return r.GameName(name)
	}
	return name
}

// TrackFolders is implemented by games that keep setups in <track>/<file> with the car named inside the
// file (Le Mans Ultimate, D-263), instead of the usual <car>/<track>/<file>.
type TrackFolders interface{ TrackFoldersOnly() bool }

// SetupDir returns the folder, inside the setups folder and written with "/", where a setup of this car
// and track belongs. g may be nil (a game that is no longer supported): <car>/<track>.
func SetupDir(g Game, car, trackFolder string) string {
	if t, ok := g.(TrackFolders); ok && t.TrackFoldersOnly() {
		return trackFolder
	}
	if trackFolder == "" { // setups straight in the car folder (iRacing, D-281)
		return car
	}
	return car + "/" + trackFolder
}

// SetupCarReader is implemented by games whose setup files name their car other than in ACC's carName
// field (LMU, D-263). Importing refuses a setup of another car.
type SetupCarReader interface {
	SetupCar(fields []setup.Field) string
}

// SetupCar returns the car a setup file is for, as the game's car ids write it ("" = the file doesn't say).
func SetupCar(g Game, fields []setup.Field) string {
	if r, ok := g.(SetupCarReader); ok {
		return r.SetupCar(fields)
	}
	for _, f := range fields {
		if f.Path == "carName" {
			return f.Value
		}
	}
	return ""
}

// Learner is implemented by games that learn what their setup files hold from somewhere else than the files
// (iRacing's setup values from its session text, D-281; which car a RaceRoom or AMS2 setup is for, from the live
// data, D-282, D-283). The library gives them a function to call when they learned something new: the game's
// folder is then read again (after a quiet moment, and not while driving).
type Learner interface{ OnLearned(changed func()) }

// CarMatcher is implemented by games whose live data writes a car's name differently than its setups.
type CarMatcher interface{ SameCar(a, b string) bool }

// Short returns the game's short name (default: its ID in capitals, e.g. "ACC").
func Short(g Game) string {
	if s, ok := g.(Shorter); ok {
		return s.Short()
	}
	return strings.ToUpper(g.ID())
}

// Ext returns the file extension of the game's setup files, with the dot (default ".json").
func Ext(g Game) string {
	if f, ok := g.(SetupFiles); ok {
		return f.SetupExt()
	}
	return ".json"
}

// ReadOnlyReason returns why SetupMan never writes this game's setups ("" = it may, when allowed).
func ReadOnlyReason(g Game) string {
	if r, ok := g.(ReadOnly); ok {
		return r.ReadOnlyReason()
	}
	if r, ok := g.(GameNamedFiles); ok {
		return r.GameNamedReason()
	}
	return ""
}

// SavePiece reports whether a setup's stored bytes are only its piece of the game's one save file (AC Rally,
// game.ReadOnly): it is then exported as text, and recognised by hand, never from file times.
func SavePiece(g Game) bool {
	_, ok := g.(ReadOnly)
	return ok
}

// TrackMatcher is implemented by games whose setups are sorted by track differently from how the live data names
// the track (iRacing: setups in a folder "Spa" or named after it, sessions on "spa up", D-281). SetupTrack gives
// the setups' track for a session's track ("" = the same).
type TrackMatcher interface {
	SetupTrack(sessionTrack string) string
}

// ValuesHint is implemented by games whose setup files SetupMan can't read itself (encrypted: iRacing,
// RaceRoom, AMS2): the setup page says why no values are shown and, where possible, how to get them.
type ValuesHint interface{ ValuesHint() string }

// GameNamedFiles is implemented by games that name their setup files themselves, one file per car and track
// (AMS2, D-283): SetupMan reads and versions them like any game's setups, but never writes, renames or hides
// them (game.ReadOnlyReason gives the reason). Unlike ReadOnly (one save file for every setup, AC Rally), the
// setup driven is still recognised from the files.
type GameNamedFiles interface{ GameNamedReason() string }

// CarNameRule is implemented by games whose setup file names must start with the car (RaceRoom, D-282:
// "<car>_<setup name>.svm"). SafeNameFor uses it.
type CarNameRule interface {
	GameNameFor(car, name string) string
	SplitName(car, name string) (prefix, rest string) // the car part and the part the user chose
}

// SafeNameFor returns a setup name the game can load, for a setup of this car.
func SafeNameFor(g Game, car, name string) string {
	if r, ok := g.(CarNameRule); ok && name != "" {
		return r.GameNameFor(car, name)
	}
	return SafeName(g, name)
}

// TrackFolderNamer is implemented by games whose track folders are named differently from their track ids
// (RaceRoom: "Spa-Francorchamps/Grand Prix", D-282). It names the folder for a track not in the folder yet.
type TrackFolderNamer interface {
	TrackFolder(track string) string
}
