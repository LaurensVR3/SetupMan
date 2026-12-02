//go:build !windows

package acc

import "errors"

// View is only available on Windows.
type View struct{}

func OpenView(name string, size int) (*View, error) {
	return nil, errors.New("shared memory is only available on Windows")
}
func (v *View) Read() []byte                    { return nil }
func (v *View) Close()                          {}
func (v *View) ReadAt(dst []byte, off int) bool { return false }
