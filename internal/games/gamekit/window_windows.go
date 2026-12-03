package gamekit

import (
	"strings"

	"golang.org/x/sys/windows"
)

// WindowOf reports whether a window handle names an open window of a program with one of these file
// names. A game's shared memory can name the game's window: a block left open by another program
// after the game closed names a window that is gone (LMU and SimHub, D-272). When the window's program
// can't be read, the answer is true: only a window that is surely gone or surely another program's
// counts as not the game's.
func WindowOf(hwnd uintptr, exes ...string) bool {
	h := windows.HWND(hwnd)
	if hwnd == 0 || !windows.IsWindow(h) {
		return false
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid == 0 {
		return true
	}
	name, ok := imageName(pid)
	if !ok || name == "" {
		return true
	}
	for _, x := range exes {
		if strings.EqualFold(name, x) {
			return true
		}
	}
	return false
}
