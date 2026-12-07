// Package input lets the user start and stop lap video without leaving the game (spec D-288): a
// keyboard hotkey anywhere in Windows, or a button on a wheel or button box. Buttons come from
// Windows Raw Input as the device reports them (no polling, D-13); the device's buttons are read
// only while a button is chosen or being learned.
package input

import (
	"errors"
	"fmt"
	"strings"
)

// Button is a button on a game controller.
type Button struct {
	Device string `json:"device"` // readable name as the device reports it, e.g. "Wheel Base"
	ID     string `json:"id"`     // vendor and product, e.g. "VID_1234&PID_5678"
	Button int    `json:"button"` // button number as the device numbers them (from 1)
}

// Hotkey is a parsed keyboard shortcut.
type Hotkey struct {
	Mods uint32 // MOD_ALT 1, MOD_CONTROL 2, MOD_SHIFT 4, MOD_WIN 8
	VK   uint32 // Windows virtual-key code
	Text string // normalised, e.g. "Ctrl+Alt+R"
}

// Modifier bits (as RegisterHotKey wants them).
const (
	ModAlt   = 0x1
	ModCtrl  = 0x2
	ModShift = 0x4
	ModWin   = 0x8
)

var namedKeys = map[string]uint32{
	"SPACE": 0x20, "PAGEUP": 0x21, "PAGEDOWN": 0x22, "END": 0x23, "HOME": 0x24, "INSERT": 0x2D, "DELETE": 0x2E,
	"PAUSE": 0x13, "SCROLLLOCK": 0x91, "LEFT": 0x25, "UP": 0x26, "RIGHT": 0x27, "DOWN": 0x28,
	"NUMPADMULTIPLY": 0x6A, "NUMPADADD": 0x6B, "NUMPADSUBTRACT": 0x6D, "NUMPADDECIMAL": 0x6E, "NUMPADDIVIDE": 0x6F,
}

var keyNames = map[string]string{"PAGEUP": "PageUp", "PAGEDOWN": "PageDown", "SCROLLLOCK": "ScrollLock",
	"NUMPADMULTIPLY": "NumpadMultiply", "NUMPADADD": "NumpadAdd", "NUMPADSUBTRACT": "NumpadSubtract",
	"NUMPADDECIMAL": "NumpadDecimal", "NUMPADDIVIDE": "NumpadDivide"}

// ParseHotkey reads a shortcut such as "Ctrl+Alt+R" or "Ctrl+Shift+F9". It needs at least one of
// Ctrl, Alt or Win (a plain key would stop working everywhere else), except F13 … F24.
func ParseHotkey(s string) (Hotkey, error) {
	var h Hotkey
	parts := strings.Split(strings.ReplaceAll(s, " ", ""), "+")
	var names []string
	for i, p := range parts {
		u := strings.ToUpper(p)
		if p == "" {
			return h, fmt.Errorf("the shortcut %q is incomplete", s)
		}
		if i < len(parts)-1 {
			switch u {
			case "CTRL", "CONTROL":
				h.Mods |= ModCtrl
			case "ALT":
				h.Mods |= ModAlt
			case "SHIFT":
				h.Mods |= ModShift
			case "WIN", "WINDOWS":
				h.Mods |= ModWin
			default:
				return h, fmt.Errorf("%q is not Ctrl, Alt, Shift or Win", p)
			}
			continue
		}
		var name string
		switch {
		case len(u) == 1 && (u[0] >= 'A' && u[0] <= 'Z' || u[0] >= '0' && u[0] <= '9'):
			h.VK, name = uint32(u[0]), u
		case len(u) >= 2 && u[0] == 'F' && isDigits(u[1:]):
			n := atoi(u[1:])
			if n < 1 || n > 24 {
				return h, fmt.Errorf("there is no key %s", p)
			}
			h.VK, name = uint32(0x70+n-1), u
		case strings.HasPrefix(u, "NUMPAD") && len(u) == 7 && u[6] >= '0' && u[6] <= '9':
			h.VK, name = uint32(0x60+u[6]-'0'), "Numpad"+u[6:]
		default:
			vk, ok := namedKeys[u]
			if !ok {
				return h, fmt.Errorf("the key %q can't be used for a shortcut", p)
			}
			h.VK, name = vk, u
			if n, ok := keyNames[u]; ok {
				name = n
			} else {
				name = u[:1] + strings.ToLower(u[1:])
			}
		}
		names = append(names, name)
	}
	if h.VK == 0 {
		return h, errors.New("the shortcut has no key")
	}
	if h.Mods&(ModCtrl|ModAlt|ModWin) == 0 && !(h.VK >= 0x7C && h.VK <= 0x87) {
		return h, errors.New("use Ctrl, Alt or Win with the key (e.g. Ctrl+Alt+R), so the key keeps working in other programs")
	}
	var mods []string
	for _, m := range []struct {
		bit  uint32
		name string
	}{{ModCtrl, "Ctrl"}, {ModAlt, "Alt"}, {ModShift, "Shift"}, {ModWin, "Win"}} {
		if h.Mods&m.bit != 0 {
			mods = append(mods, m.name)
		}
	}
	h.Text = strings.Join(append(mods, names...), "+")
	return h, nil
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// ErrUnsupported: this platform has no hotkeys or controller buttons.
var ErrUnsupported = errors.New("hotkeys and controller buttons work on Windows only")

// ErrNoPress: nothing was pressed while learning.
var ErrNoPress = errors.New("no button was pressed")
