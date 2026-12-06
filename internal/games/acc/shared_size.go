package acc

import "fmt"

// TooSmallError: the game's shared memory block exists but is smaller than the layout SetupMan knows. After a
// game update this means the layout changed; it is not the same as no block (plugins off, game closed).
type TooSmallError struct {
	Name       string
	Have, Want int
}

func (e *TooSmallError) Error() string {
	return fmt.Sprintf("shared memory %s is %d bytes, SetupMan's layout needs %d", e.Name, e.Have, e.Want)
}
