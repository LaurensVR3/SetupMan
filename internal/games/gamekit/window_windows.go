package gamekit

import (
	"runtime"
	"strings"
	"sync"
	"unsafe"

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

// Window is a program's top-level window: what OBS's window capture needs to find it (D-301).
type Window struct {
	Title, Class, Exe string
	W, H              int // size of the picture inside the frame (pixels)
}

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procGetWindowTxt = user32.NewProc("GetWindowTextW")
	procClientRect   = user32.NewProc("GetClientRect")
	// procDpiContext: window sizes in real pixels, not scaled to 100 % (a game on a 125 % screen; cloud review 2026-12-08)
	procDpiContext = user32.NewProc("SetThreadDpiAwarenessContext")
)

// windowHunt is the state of one MainWindow search. Go can make only a limited number of Windows
// callbacks, so there is one, shared, and searches take turns.
var windowHunt struct {
	sync.Mutex
	want  map[string]string // lower-case program name -> as the game spells it
	names map[uint32]string // program per process ID
	best  Window
}

var enumWindowCB = windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
	s := &windowHunt
	if !windows.IsWindowVisible(h) {
		return 1
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid == 0 {
		return 1
	}
	name, seen := s.names[pid]
	if !seen {
		name, _ = imageName(pid)
		s.names[pid] = name
	}
	exe, ok := s.want[name]
	if !ok {
		return 1
	}
	var r windows.Rect
	if ok, _, _ := procClientRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return 1
	}
	w, hh := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if w*hh <= s.best.W*s.best.H {
		return 1
	}
	title := make([]uint16, 512)
	n, _, _ := procGetWindowTxt.Call(uintptr(h), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	class := make([]uint16, 256)
	c, _ := windows.GetClassName(h, &class[0], int32(len(class)))
	s.best = Window{Title: windows.UTF16ToString(title[:n]), Class: windows.UTF16ToString(class[:c]), Exe: exe, W: w, H: hh}
	return 1
})

// MainWindow finds the largest visible window of a running program with one of these file names (a game
// may also have a small launcher or splash window). ok is false when none is open.
func MainWindow(exes ...string) (Window, bool) {
	s := &windowHunt
	s.Lock()
	defer s.Unlock()
	s.want, s.names, s.best = map[string]string{}, map[uint32]string{}, Window{}
	for _, x := range exes {
		s.want[strings.ToLower(x)] = x
	}
	if procDpiContext.Find() == nil { // Windows 10 1607 and newer
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const perMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
		if old, _, _ := procDpiContext.Call(perMonitorV2); old != 0 {
			defer procDpiContext.Call(old)
		}
	}
	_ = windows.EnumWindows(enumWindowCB, nil)
	return s.best, s.best.W > 0 && s.best.H > 0
}
