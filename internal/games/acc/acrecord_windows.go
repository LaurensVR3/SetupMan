package acc

import (
	"errors"

	"setupman/internal/game"
)

// acReader keeps AC's physics and graphics pages mapped while recording (one memory copy per reading).
type acReader struct {
	fields      []acField
	phys, graph *sharedView
	exes        []string
	reads       int
}

func (s *ACLive) open(fields []acField) (game.ExtraReader, error) {
	return openFields(s.r.exes, fields)
}

// openFields maps the physics and graphics pages of AC or ACC (the same names and, for these values, the same layout).
func openFields(exes []string, fields []acField) (game.ExtraReader, error) {
	if !processRunning(exes...) {
		return nil, errors.New("the game is not running")
	}
	p, err := openView(physicsMapName, acPhysicsSize)
	if err != nil {
		return nil, err
	}
	gr, err := openView(graphicsMapName, acGraphicsSize)
	if err != nil {
		p.close()
		return nil, err
	}
	return &acReader{fields: fields, phys: p, graph: gr, exes: exes}, nil
}

func (r *acReader) Read(dst []float32) (live, ok bool) {
	// The mapping stays valid after AC closes; check the program now and then (about every 5 s).
	if r.reads++; r.reads%250 == 0 && !processRunning(r.exes...) {
		return false, false
	}
	return parseAC(r.fields, r.phys.read(), r.graph.read(), dst), true
}

func (r *acReader) Close() {
	r.phys.close()
	r.graph.close()
}
