//go:build !windows

package backupfolder

func freeBytes(string) (uint64, bool) { return 0, false }
