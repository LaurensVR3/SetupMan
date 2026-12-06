package gamekit

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// C structs of the games' shared memory headers, written as member lists so that SetupMan works out every
// offset the way the C compiler does (natural alignment, limited by the header's #pragma pack). A change
// in a game's header is then a change in the list, not in a column of numbers.

// Member is one field of a C struct. Kinds: "d" double, "q" 64-bit int, "f" float, "i" int32, "u" uint32,
// "h" int16, "b" one byte (char, bool, uint8); a number after the letter makes an array ("f4", "c64"), and
// "s:<name>" or "s:<name>*N" is a struct defined before (or N of them).
type Member struct{ Name, Kind string }

// Struct is a C struct with its members' offsets.
type Struct struct {
	Name   string
	Size   int
	Align  int
	Offset map[string]int
	Count  map[string]int // number of elements of an array member
	Sub    map[string]*Struct
}

// Structs is a set of structs with one packing (the header's #pragma pack; 0 = the compiler's natural 8).
type Structs struct {
	Pack int
	m    map[string]*Struct
}

// NewStructs starts a set with this packing.
func NewStructs(pack int) *Structs {
	if pack <= 0 {
		pack = 8
	}
	return &Structs{Pack: pack, m: map[string]*Struct{}}
}

// Get returns a defined struct (nil = not defined).
func (ss *Structs) Get(name string) *Struct { return ss.m[name] }

func (ss *Structs) kind(kind string) (size, align, count int, sub *Struct) {
	count = 1
	if strings.HasPrefix(kind, "s:") {
		name := kind[2:]
		if i := strings.IndexByte(name, '*'); i >= 0 {
			fmt.Sscanf(name[i+1:], "%d", &count)
			name = name[:i]
		}
		s := ss.m[name]
		if s == nil {
			panic("gamekit: unknown struct " + name)
		}
		return s.Size * count, s.Align, count, s
	}
	elem := kind[:1]
	if len(kind) > 1 {
		if _, err := fmt.Sscanf(kind[1:], "%d", &count); err != nil {
			panic("gamekit: bad kind " + kind)
		}
	}
	var n int
	switch elem {
	case "d", "q":
		n = 8
	case "f", "i", "u":
		n = 4
	case "h":
		n = 2
	case "b", "c":
		n = 1
	default:
		panic("gamekit: unknown kind " + kind)
	}
	return n * count, min(n, ss.Pack), count, nil
}

// Define adds a struct and works out its members' offsets and its size.
func (ss *Structs) Define(name string, members []Member) *Struct {
	s := &Struct{Name: name, Align: 1, Offset: map[string]int{}, Count: map[string]int{}, Sub: map[string]*Struct{}}
	off := 0
	for _, m := range members {
		size, align, count, sub := ss.kind(m.Kind)
		align = min(align, ss.Pack)
		off = (off + align - 1) / align * align
		if _, dup := s.Offset[m.Name]; dup {
			panic("gamekit: member " + m.Name + " twice in " + name)
		}
		s.Offset[m.Name], s.Count[m.Name] = off, count
		if sub != nil {
			s.Sub[m.Name] = sub
		}
		s.Align = max(s.Align, align)
		off += size
	}
	s.Size = (off + s.Align - 1) / s.Align * s.Align
	ss.m[name] = s
	return s
}

// At returns a member's offset; it panics on a name that isn't in the struct (a typing error in SetupMan).
func (s *Struct) At(name string) int {
	o, ok := s.Offset[name]
	if !ok {
		panic("gamekit: no member " + name + " in " + s.Name)
	}
	return o
}

// Little-endian readers for a copied block.

func I32(b []byte, o int) int     { return int(int32(binary.LittleEndian.Uint32(b[o:]))) }
func U32(b []byte, o int) uint32  { return binary.LittleEndian.Uint32(b[o:]) }
func I16(b []byte, o int) int     { return int(int16(binary.LittleEndian.Uint16(b[o:]))) }
func F32(b []byte, o int) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[o:]))) }
func F64(b []byte, o int) float64 { return math.Float64frombits(binary.LittleEndian.Uint64(b[o:])) }

// CText reads a zero-terminated text of at most n bytes; ok = false when it holds no readable text (control
// characters or broken UTF-8 before the end), as when the field's place has moved after a game update.
func CText(b []byte, o, n int) (string, bool) {
	if o < 0 || o+n > len(b) {
		return "", false
	}
	s := b[o : o+n]
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	for _, c := range s {
		if c < 0x20 && c != '\t' {
			return "", false
		}
	}
	if !utf8.Valid(s) {
		// many games write Windows-1252 / Latin-1 names: accept them as Latin-1 letters
		rs := make([]rune, len(s))
		for i, c := range s {
			rs[i] = rune(c)
		}
		return strings.TrimSpace(string(rs)), true
	}
	return strings.TrimSpace(string(s)), true
}
