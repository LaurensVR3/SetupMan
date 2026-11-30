//go:build !windows

// Package recycle moves files to the Windows Recycle Bin.
package recycle

import "errors"

// Move is only available on Windows.
func Move(paths []string) error { return errors.New("there is no Recycle Bin on this system") }
