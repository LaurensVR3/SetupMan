package ace

import (
	"os"
	"testing"
)

// The tests don't depend on the game installed on this PC.
func TestMain(m *testing.M) {
	steamBuild = func() string { return "" }
	LimitsFile = ""
	os.Exit(m.Run())
}
