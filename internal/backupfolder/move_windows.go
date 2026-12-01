package backupfolder

import "golang.org/x/sys/windows"

// moveNew gives a file its name, unless there is a file with that name already (os.ErrExist).
func moveNew(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(f, t, windows.MOVEFILE_WRITE_THROUGH) // without MOVEFILE_REPLACE_EXISTING
}
