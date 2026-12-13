//go:build !windows

package acc

import (
	"errors"

	"setupman/internal/game"
)

// open: AC's shared memory exists only on Windows.
func (s *ACLive) open([]acField) (game.ExtraReader, error) { return nil, errors.New("not supported") }

func openFields([]string, []acField) (game.ExtraReader, error) {
	return nil, errors.New("not supported")
}
