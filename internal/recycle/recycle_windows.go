// Package recycle moves files to the Windows Recycle Bin, and only there: Windows deletes a file for good
// without asking when the bin is switched off, too small, or the file is on a network drive, so all of that
// is checked first and refused.
package recycle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procFileOperation = shell32.NewProc("SHFileOperationW")
	procQueryBin      = shell32.NewProc("SHQueryRecycleBinW")
)

// bin is what Windows says about the Recycle Bin of one drive.
type bin struct {
	off       bool
	max, used int64 // bytes
	items     int64
}

// Move moves files to the Recycle Bin, all on one local drive, or returns an error. Nothing is deleted
// when the bin can't take them all.
func Move(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	root, total := "", int64(0)
	for _, p := range paths {
		if !filepath.IsAbs(p) || strings.ContainsAny(p, "*?\x00") {
			return fmt.Errorf("%s: not a full file path", p)
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%s is not a file", p)
		}
		total += st.Size()
		r := filepath.VolumeName(p) + `\`
		if root == "" {
			root = r
		}
		if !strings.EqualFold(r, root) {
			return errors.New("the files are on different drives")
		}
	}
	b, err := look(root)
	if err != nil {
		return err
	}
	if err := b.accepts(total); err != nil {
		return err
	}
	if err := move(paths); err != nil {
		return err
	}
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("%s could not be moved to the Recycle Bin; another program may be using it", filepath.Base(p))
		}
	}
	return nil
}

// accepts says whether the bin can take this many bytes without dropping anything, old or new.
func (b bin) accepts(total int64) error {
	switch {
	case b.off:
		return errors.New("the Recycle Bin is switched off for this drive, so files would be deleted for good; nothing was deleted")
	case b.max <= 0:
		return errors.New("Windows does not say how much the Recycle Bin of this drive may hold; nothing was deleted")
	case b.used+total > b.max:
		return errors.New("the Recycle Bin of this drive is too full or too small for these files; empty it first. Nothing was deleted")
	}
	return nil
}

func look(root string) (bin, error) {
	var b bin
	r, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return b, err
	}
	if windows.GetDriveType(r) != windows.DRIVE_FIXED {
		return b, errors.New("these files are not on a drive of this PC that has a Recycle Bin; nothing was deleted")
	}
	for _, k := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if key, err := registry.OpenKey(k, `Software\Microsoft\Windows\CurrentVersion\Policies\Explorer`, registry.QUERY_VALUE); err == nil {
			if v, _, err := key.GetIntegerValue("NoRecycleFiles"); err == nil && v != 0 {
				b.off = true
			}
			key.Close()
		}
	}
	var name [64]uint16
	if err := windows.GetVolumeNameForVolumeMountPoint(r, &name[0], uint32(len(name))); err != nil {
		return b, err
	}
	vol := windows.UTF16ToString(name[:]) // \\?\Volume{guid}\
	i, j := strings.IndexByte(vol, '{'), strings.IndexByte(vol, '}')
	if i < 0 || j < i {
		return b, nil
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\BitBucket\Volume\`+vol[i:j+1], registry.QUERY_VALUE)
	if err != nil {
		return b, nil // max stays 0: refused
	}
	defer key.Close()
	if v, _, err := key.GetIntegerValue("NukeOnDelete"); err != nil || v != 0 {
		b.off = true
	}
	if v, _, err := key.GetIntegerValue("MaxCapacity"); err == nil {
		b.max = int64(v) << 20
	}
	info := struct {
		size        uint32
		_           uint32
		used, items int64
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	if hr, _, _ := procQueryBin.Call(uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&info))); hr != 0 {
		return b, errors.New("Windows could not say what is in the Recycle Bin; nothing was deleted")
	}
	b.used, b.items = info.used, info.items
	return b, nil
}

// move calls Windows' own file operation (64-bit layout of SHFILEOPSTRUCTW).
func move(paths []string) error {
	const (
		foDelete                                                 = 3
		fofSilent, fofNoConfirmation, fofAllowUndo, fofNoErrorUI = 0x4, 0x10, 0x40, 0x400
	)
	var from []uint16
	for _, p := range paths {
		u, err := windows.UTF16FromString(p) // with its closing zero
		if err != nil {
			return err
		}
		from = append(from, u...)
	}
	from = append(from, 0) // the list ends with an empty text
	op := struct {
		hwnd     uintptr
		fn       uint32
		from, to *uint16
		flags    uint16
		aborted  int32
		mappings uintptr
		title    *uint16
	}{fn: foDelete, from: &from[0], flags: fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	code, _, _ := procFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(from)
	if code != 0 {
		return fmt.Errorf("the files could not be moved to the Recycle Bin (Windows code %d); another program may be using them", code)
	}
	if op.aborted != 0 {
		return errors.New("Windows did not move all files to the Recycle Bin")
	}
	return nil
}
