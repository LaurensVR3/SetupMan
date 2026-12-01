package server

import (
	"os/exec"
	"runtime"
)

// openWindow really opens a window; tests replace it, so a test can never open one on the PC it runs on.
var openWindow = func(name, arg string) error { return exec.Command(name, arg).Start() }

// openFolder shows a folder in the file manager of the PC SetupMan runs on.
func openFolder(dir string) error {
	switch runtime.GOOS {
	case "windows":
		return openWindow("explorer.exe", dir) // explorer reports exit code 1 even when it worked
	case "darwin":
		return openWindow("open", dir)
	default:
		return openWindow("xdg-open", dir)
	}
}
