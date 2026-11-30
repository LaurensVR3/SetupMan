// Package testmode is the development option --test <folder> (D-207): a SetupMan that keeps to one
// test folder. Its data, the game folders it finds and the folders it accepts in the settings are
// all inside that folder, so it can run on a PC with the real games and a real SetupMan without
// touching either. Set up by main before anything else; off in normal use.
package testmode

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Marker is the file that marks a folder as a SetupMan test folder. SetupMan only writes it into
// an empty folder, so a real folder can never be used as a test folder by mistake.
const Marker = "setupman-test-folder.txt"

// Port is the default port in test mode: never the usual 8765 (nor 80), so a real SetupMan can start.
const Port = 8766

var root string // "" = normal use

// Enable switches test mode on for this run, with everything inside dir.
func Enable(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return err
	}
	marker := filepath.Join(abs, Marker)
	if st, err := os.Lstat(marker); err != nil || !st.Mode().IsRegular() {
		entries, err := os.ReadDir(abs)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s is not empty and not a SetupMan test folder; choose a new or empty folder", abs)
		}
		if err := os.WriteFile(marker, []byte("Test folder of SetupMan (--test). Everything in it is test data.\r\n"), 0o644); err != nil {
			return err
		}
	}
	root = abs
	return nil
}

// On reports whether this is a test run.
func On() bool { return root != "" }

// DataDir is SetupMan's own data folder in a test run.
func DataDir() string { return filepath.Join(root, "data") }

// Dir is the stand-in for one of the PC's folders, e.g. "Documents" or "Steam".
func Dir(name string) string { return filepath.Join(root, name) }

// ErrOutside is returned for a folder outside the test folder.
var ErrOutside = errors.New("this is a test run of SetupMan: only existing folders inside its test folder can be used")

// Allowed reports whether a folder may be used: always in normal use; in a test run only when it
// is inside the test folder, with no link or junction on the way (it could lead out of the folder;
// Go doesn't follow junctions, so it can't be checked where one leads). A folder that doesn't exist is refused.
func Allowed(path string) bool {
	if !On() || path == "" {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	p := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
	}
	return true
}
