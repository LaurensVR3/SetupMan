package gamekit

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var moveMemory = windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlMoveMemory")

// FakeShared makes a named shared memory block holding data, as a game would, so tests can read live data the
// way SetupMan reads it from the game. write replaces the block's bytes; closeFn removes it.
func FakeShared(name string, data []byte) (write func([]byte), closeFn func(), err error) {
	if len(data) == 0 {
		return nil, nil, errors.New("no data")
	}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, nil, err
	}
	h, err := windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_READWRITE, 0, uint32(len(data)), n)
	if err != nil {
		return nil, nil, err
	}
	addr, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE, 0, 0, uintptr(len(data)))
	if err != nil {
		windows.CloseHandle(h)
		return nil, nil, err
	}
	size := len(data)
	write = func(b []byte) {
		if len(b) > size {
			b = b[:size]
		}
		if len(b) > 0 {
			moveMemory.Call(addr, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		}
	}
	write(data)
	return write, func() {
		windows.UnmapViewOfFile(addr)
		windows.CloseHandle(h)
	}, nil
}
