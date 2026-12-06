package iracing

// iRacing's data layout ("irsdk"), the same in its live shared memory and in its .ibt telemetry files: a
// header, a list of variables (name, type, place in a row), the session text (YAML) and rows of values. Live,
// the game keeps up to four rows and writes them in turn; the newest has the highest tick count. Written from
// iRacing's own SDK header irsdk_defines.h (as published by iRacing and copied in the open-source SDKs).

import (
	"encoding/binary"
	"math"
	"strings"
)

const (
	headerSize      = 112 // irsdk_header
	diskHeaderSize  = 32  // irsdk_diskSubHeader, after the header in .ibt files
	varHeaderSize   = 144 // irsdk_varHeader: type, offset, count, countAsTime + 3 pad, name[32], desc[64], unit[32]
	maxBufs         = 4
	statusConnected = 1
)

// Variable types (irsdk_VarType).
const (
	typeChar = iota
	typeBool
	typeInt
	typeBitField
	typeFloat
	typeDouble
)

var typeSize = [...]int{typeChar: 1, typeBool: 1, typeInt: 4, typeBitField: 4, typeFloat: 4, typeDouble: 8}

// header is irsdk_header: ten int32, two padding int32, then four row descriptions (tick count, offset, two pad).
type header struct {
	Ver, Status, TickRate             int
	SessionInfoUpdate, SessionInfoLen int
	SessionInfoOffset                 int
	NumVars, VarHeaderOffset          int
	NumBuf, BufLen                    int
	Bufs                              [maxBufs]struct{ Tick, Offset int }
}

func i32(b []byte, o int) int { return int(int32(binary.LittleEndian.Uint32(b[o:]))) }

func parseHeader(b []byte) header {
	var h header
	if len(b) < headerSize {
		return h
	}
	h.Ver, h.Status, h.TickRate = i32(b, 0), i32(b, 4), i32(b, 8)
	h.SessionInfoUpdate, h.SessionInfoLen, h.SessionInfoOffset = i32(b, 12), i32(b, 16), i32(b, 20)
	h.NumVars, h.VarHeaderOffset, h.NumBuf, h.BufLen = i32(b, 24), i32(b, 28), i32(b, 32), i32(b, 36)
	for i := 0; i < maxBufs; i++ {
		h.Bufs[i].Tick, h.Bufs[i].Offset = i32(b, 48+16*i), i32(b, 52+16*i)
	}
	return h
}

// plausible: the header describes a layout SetupMan can read (version 2 is the only one iRacing has used).
func (h header) plausible(size int) bool {
	if h.Ver != 2 || h.NumVars <= 0 || h.NumVars > 4096 || h.BufLen <= 0 || h.BufLen > 1<<20 || h.NumBuf < 1 || h.NumBuf > maxBufs {
		return false
	}
	if h.VarHeaderOffset < headerSize || h.VarHeaderOffset+h.NumVars*varHeaderSize > size {
		return false
	}
	return h.SessionInfoLen >= 0 && h.SessionInfoOffset >= 0 && h.SessionInfoOffset+h.SessionInfoLen <= size
}

// latest is the row with the highest tick count (live data).
func (h header) latest() int {
	best := 0
	for i := 1; i < h.NumBuf; i++ {
		if h.Bufs[i].Tick > h.Bufs[best].Tick {
			best = i
		}
	}
	return best
}

// variable is one value in a row.
type variable struct {
	Type, Offset, Count int
	Name, Desc, Unit    string
}

func cstr(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

// parseVars reads n variable descriptions; variables that don't fit a row of rowLen bytes are left out.
func parseVars(b []byte, n, rowLen int) map[string]variable {
	vars := make(map[string]variable, n)
	for i := 0; i < n && (i+1)*varHeaderSize <= len(b); i++ {
		o := i * varHeaderSize
		v := variable{Type: i32(b, o), Offset: i32(b, o+4), Count: i32(b, o+8),
			Name: cstr(b[o+16 : o+48]), Desc: cstr(b[o+48 : o+112]), Unit: cstr(b[o+112 : o+144])}
		if v.Type < 0 || v.Type >= len(typeSize) || v.Count < 1 || v.Offset < 0 || v.Offset+v.Count*typeSize[v.Type] > rowLen || v.Name == "" {
			continue
		}
		vars[v.Name] = v
	}
	return vars
}

// row is one row of values with the variables that describe it.
type row struct {
	vars map[string]variable
	b    []byte
}

// at returns element i of a variable as a number (ok = false: no such variable).
func (r row) at(name string, i int) (float64, bool) {
	v, ok := r.vars[name]
	if !ok || i < 0 || i >= v.Count {
		return 0, false
	}
	o := v.Offset + i*typeSize[v.Type]
	if o+typeSize[v.Type] > len(r.b) {
		return 0, false
	}
	switch v.Type {
	case typeChar, typeBool:
		return float64(r.b[o]), true
	case typeInt:
		return float64(i32(r.b, o)), true
	case typeBitField:
		return float64(binary.LittleEndian.Uint32(r.b[o:])), true
	case typeFloat:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(r.b[o:]))), true
	case typeDouble:
		return math.Float64frombits(binary.LittleEndian.Uint64(r.b[o:])), true
	}
	return 0, false
}

// f returns a variable's (first) value; 0 when there is none.
func (r row) f(name string) float64 {
	v, _ := r.at(name, 0)
	return v
}

// has reports whether the row has the variable.
func (r row) has(name string) bool {
	_, ok := r.vars[name]
	return ok
}

// i returns a variable as a whole number.
func (r row) i(name string) int { return int(r.f(name)) }

// b returns a bool variable.
func (r row) bit(name string) bool { return r.f(name) != 0 }

// sessionText cuts the session YAML out of its place (iRacing writes it in Windows-1252; the few non-ASCII
// letters are names of drivers and tracks, turned into their Unicode letters).
func sessionText(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	rs := make([]rune, len(b))
	for i, c := range b {
		rs[i] = cp1252(c)
	}
	return string(rs)
}

// cp1252 turns one Windows-1252 byte into its letter.
func cp1252(c byte) rune {
	if c < 0x80 || c >= 0xA0 {
		return rune(c)
	}
	const high = "€�‚ƒ„…†‡ˆ‰Š‹Œ�Ž��‘’“”•–—˜™š›œ�žŸ"
	return []rune(high)[c-0x80]
}
