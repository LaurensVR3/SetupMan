package input

import "testing"

func TestParseHotkey(t *testing.T) {
	for in, want := range map[string]string{"ctrl+alt+r": "Ctrl+Alt+R", "Shift + Ctrl + F9": "Ctrl+Shift+F9", "F13": "F13",
		"alt+numpad5": "Alt+Numpad5", "Ctrl+PageUp": "Ctrl+PageUp", "win+shift+home": "Shift+Win+Home"} {
		h, err := ParseHotkey(in)
		if err != nil || h.Text != want {
			t.Errorf("%q: %q, %v (want %q)", in, h.Text, err, want)
		}
	}
	for _, bad := range []string{"", "R", "Shift+R", "Ctrl+", "Ctrl+Alt+F25", "Hyper+R", "Ctrl+Alt+Tab", "Ctrl+Alt"} {
		if h, err := ParseHotkey(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, h.Text)
		}
	}
	h, _ := ParseHotkey("Ctrl+Alt+R")
	if h.Mods != ModCtrl|ModAlt || h.VK != 'R' {
		t.Errorf("Ctrl+Alt+R = %+v", h)
	}
}
