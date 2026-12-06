package r3e

import "testing"

// Sizes worked out from r3e.h 3.6 (pack 1): checked against the header's own all_drivers_offset at runtime too.
func TestLayoutSizes(t *testing.T) {
	t.Logf("player %d driverInfo %d driverData %d shared %d drivers at %d", playerT.Size, driverInfoT.Size, driverDataT.Size, sharedT.Size, sharedT.At("num_cars"))
	if driverInfoT.Size != 64+10*4+6*4 {
		t.Fatalf("driver info %d", driverInfoT.Size)
	}
}
