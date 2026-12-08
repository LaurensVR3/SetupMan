package gamekit

import "testing"

// The test program itself has no window; Explorer (the taskbar) is there on every desktop.
func TestMainWindow(t *testing.T) {
	if _, ok := MainWindow("no-such-program.exe"); ok {
		t.Fatal("found a window of a program that doesn't run")
	}
	w, ok := MainWindow("EXPLORER.EXE")
	if !ok {
		t.Skip("no Explorer window (no desktop?)")
	}
	if w.Exe != "EXPLORER.EXE" || w.W <= 0 || w.H <= 0 {
		t.Fatalf("got %+v", w)
	}
}
