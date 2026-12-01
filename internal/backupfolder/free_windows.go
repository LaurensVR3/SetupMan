package backupfolder

import "golang.org/x/sys/windows"

// freeBytes is the free room on the drive with the folder.
func freeBytes(folder string) (uint64, bool) {
	p, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return 0, false
	}
	var free uint64
	if windows.GetDiskFreeSpaceEx(p, &free, nil, nil) != nil {
		return 0, false
	}
	return free, true
}
