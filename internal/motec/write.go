package motec

// Writing a new MoTeC log for a game that writes none of its own (AC, spec D-204). The file is laid
// out like ACC's: the same header and channel descriptions, every channel as 4-byte floats, so Open
// reads it back and MoTeC i2 can open it. It is only ever written into SetupMan's own folder.

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// WriteChannel is one channel to write: its samples at Hz per second.
type WriteChannel struct {
	Name, Short, Unit string
	Hz                int
	Data              []float32
}

// WriteInfo is what the header says about the log.
type WriteInfo struct {
	Date, Time string // "25/11/2026", "21:04:05", as ACC writes them
	Driver     string
	Vehicle    string // the car
	Venue      string // the track
	Session    string // e.g. "practice"
	Comment    string
}

const eventSize = 64 + 64 + 1024 + 2

// Write writes a .ld file holding the channels. Header fields after the documented ones are those
// ACC writes (device "ADL", version 420); MoTeC i2 checks them.
func Write(w io.Writer, info WriteInfo, chans []WriteChannel) error {
	if len(chans) == 0 {
		return errors.New("motec: no channels")
	}
	le := binary.LittleEndian
	eventAt := int64(headerSize)
	metaAt := eventAt + eventSize
	dataAt := metaAt + int64(len(chans))*channelSize
	end := dataAt
	for _, c := range chans {
		if c.Hz <= 0 || c.Hz > 10000 || c.Name == "" {
			return errors.New("motec: bad channel " + c.Name)
		}
		end += 4 * int64(len(c.Data))
	}
	if end > math.MaxUint32 {
		return errors.New("motec: the log is too large")
	}

	hdr := make([]byte, headerSize)
	le.PutUint32(hdr[0:], 0x40)
	le.PutUint32(hdr[8:], uint32(metaAt))
	le.PutUint32(hdr[12:], uint32(dataAt))
	le.PutUint32(hdr[36:], uint32(eventAt))
	le.PutUint16(hdr[64:], 1)
	le.PutUint16(hdr[66:], 0x4240)
	le.PutUint16(hdr[68:], 0xF)
	le.PutUint32(hdr[70:], 0x1F44)
	copy(hdr[74:82], "ADL")
	le.PutUint16(hdr[82:], 420)
	le.PutUint16(hdr[84:], 0xADB0)
	le.PutUint16(hdr[0x56:], uint16(len(chans)))
	putStr(hdr[0x5e:0x6e], info.Date)
	putStr(hdr[0x7e:0x8e], info.Time)
	putStr(hdr[0x9e:0xde], info.Driver)
	putStr(hdr[0xde:0x11e], info.Vehicle)
	putStr(hdr[0x15e:0x19e], info.Venue)
	le.PutUint32(hdr[0x5de:], 0xC81A4)
	putStr(hdr[0x624:0x664], info.Session)

	ev := make([]byte, eventSize)
	putStr(ev[0:64], info.Session)
	putStr(ev[64:128], info.Session)
	putStr(ev[128:1152], info.Comment)

	metas := make([]byte, len(chans)*channelSize)
	off := dataAt
	for i, c := range chans {
		m := metas[i*channelSize : (i+1)*channelSize]
		if i > 0 {
			le.PutUint32(m[0:], uint32(metaAt+int64(i-1)*channelSize))
		}
		if i < len(chans)-1 {
			le.PutUint32(m[4:], uint32(metaAt+int64(i+1)*channelSize))
		}
		le.PutUint32(m[8:], uint32(off))
		le.PutUint32(m[12:], uint32(len(c.Data)))
		le.PutUint16(m[16:], uint16(0x2EE1+i))
		le.PutUint16(m[18:], 0x07) // float
		le.PutUint16(m[20:], 4)
		le.PutUint16(m[22:], uint16(c.Hz))
		le.PutUint16(m[26:], 1) // multiplier
		le.PutUint16(m[28:], 1) // scale
		putStr(m[32:64], c.Name)
		putStr(m[64:72], c.Short)
		putStr(m[72:84], c.Unit)
		off += 4 * int64(len(c.Data))
	}

	bw := bufio.NewWriterSize(w, 1<<16)
	bw.Write(hdr)
	bw.Write(ev)
	bw.Write(metas)
	var b [4]byte
	for _, c := range chans {
		for _, v := range c.Data {
			le.PutUint32(b[:], math.Float32bits(v))
			bw.Write(b[:])
		}
	}
	return bw.Flush()
}

// putStr writes s into a fixed, zero-padded field (cut to fit, one byte kept for the zero).
func putStr(dst []byte, s string) {
	if len(s) > len(dst)-1 {
		s = s[:len(dst)-1]
	}
	copy(dst, s)
}
