package library

import (
	"os"
	"syscall"
	"time"
)

// createdAt is when a file was created (Windows keeps it apart from the last change).
func createdAt(fi os.FileInfo) time.Time {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return fi.ModTime()
}
