package acc

import "unsafe"

// View keeps another game's shared-memory block mapped while it is recorded (AC EVO, AC Rally).
type View struct{ v *sharedView }

// OpenView maps a block of shared memory for reading.
func OpenView(name string, size int) (*View, error) {
	v, err := openView(name, size)
	if err != nil {
		return nil, err
	}
	return &View{v}, nil
}

// Read copies the block; the slice is only good until the next Read.
func (v *View) Read() []byte { return v.v.read() }

// Close ends the mapping.
func (v *View) Close() { v.v.close() }

// ReadAt copies len(dst) bytes from offset off of the block (false = outside the mapped part): for a big
// block of which only a few parts are needed (LMU).
func (v *View) ReadAt(dst []byte, off int) bool {
	if off < 0 || len(dst) == 0 || off+len(dst) > len(v.v.buf) {
		return false
	}
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&dst[0])), v.v.addr+uintptr(off), uintptr(len(dst)))
	return true
}
