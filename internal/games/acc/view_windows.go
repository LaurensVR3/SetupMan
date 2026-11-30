package acc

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
