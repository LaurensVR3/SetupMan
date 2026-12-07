//go:build !windows

package library

import (
	"os"
	"time"
)

func createdAt(fi os.FileInfo) time.Time { return fi.ModTime() }
