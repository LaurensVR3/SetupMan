//go:build windows

package input

import (
	"testing"
	"time"
)

var procKeybdEvent = user32.NewProc("keybd_event")

// TestHotkey registers a shortcut nobody uses and presses it with synthetic key presses.
func TestHotkey(t *testing.T) {
	got := make(chan string, 4)
	w, err := Start(func(src string) { got <- src })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.SetHotkey("Ctrl+Alt+Shift+F23"); err != nil {
		t.Skip("shortcut not available here:", err)
	}
	const keyUp = 0x2
	for _, vk := range []uintptr{0x11, 0x12, 0x10, 0x86} { // Ctrl, Alt, Shift, F23 down
		procKeybdEvent.Call(vk, 0, 0, 0)
	}
	for _, vk := range []uintptr{0x86, 0x10, 0x12, 0x11} {
		procKeybdEvent.Call(vk, 0, keyUp, 0)
	}
	select {
	case src := <-got:
		if src != "hotkey" {
			t.Fatalf("press from %q", src)
		}
	case <-time.After(3 * time.Second):
		t.Skip("no hotkey message (no interactive desktop?)")
	}
	// a second watcher can't have the same shortcut
	w2, err := Start(func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()
	if err := w2.SetHotkey("Ctrl+Alt+Shift+F23"); err == nil {
		t.Error("the same shortcut was registered twice")
	}
	if err := w.SetHotkey(""); err != nil {
		t.Fatal(err)
	}
	if err := w2.SetHotkey("Ctrl+Alt+Shift+F23"); err != nil {
		t.Errorf("free again after removing: %v", err)
	}
}

// TestLearnTimesOut: with nothing pressed, learning ends after the timeout and stops reading controllers.
func TestLearnTimesOut(t *testing.T) {
	w, err := Start(func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Learn(300 * time.Millisecond); err != ErrNoPress {
		t.Fatalf("learn: %v", err)
	}
	w.do(func() {
		if w.rawOn {
			t.Error("controllers still read after learning")
		}
	})
}
