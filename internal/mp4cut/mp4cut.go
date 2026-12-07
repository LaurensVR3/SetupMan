// Package mp4cut cuts a part out of an MP4 recording without re-encoding (spec D-289): the lap
// videos SetupMan keeps are cut out of the session recording, starting at the keyframe at or before
// the wanted start and ending at the keyframe at or after the wanted end. It reads ordinary MP4
// (sample tables in moov), fragmented MP4 (moof boxes) and OBS's Hybrid MP4, and writes an
// ordinary MP4 with the index first, so a browser can play it straight away.
package mp4cut

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"time"
)

// ErrFormat: the file is not an MP4 this package can read.
var ErrFormat = errors.New("not a readable MP4 recording")

type sample struct {
	off  int64
	size uint32
	dur  uint32
	cto  int32
	sync bool
	dts  int64
}

type track struct {
	id        uint32
	kind      string // vide, soun, ...
	timescale uint32
	tkhd      []byte // whole boxes, copied
	hdlr      []byte
	mhd       []byte // vmhd, smhd, ...
	dinf      []byte
	stsd      []byte
	mediaTime int64   // first edit's media time (media timescale)
	shift     float64 // empty edits before it, seconds
	samples   []sample
	trex      [3]uint32 // default duration, size, flags (fragmented files)
}

// presentation time (seconds) of a sample in the file's timeline
func (t *track) pts(s sample) float64 {
	return float64(s.dts+int64(s.cto)-t.mediaTime)/float64(t.timescale) + t.shift
}

type movie struct {
	timescale uint32
	tracks    []*track
	end       float64 // seconds
}

type box struct {
	typ       string
	off, size int64 // whole box
	hdr       int64 // header length
}

func (b box) body() (int64, int64) { return b.off + b.hdr, b.size - b.hdr }

// boxes lists the boxes in r between off and end.
func boxes(r io.ReaderAt, off, end int64) ([]box, error) {
	var out []box
	var h [16]byte
	for off+8 <= end {
		if _, err := r.ReadAt(h[:8], off); err != nil {
			return out, err
		}
		size := int64(binary.BigEndian.Uint32(h[:4]))
		typ := string(h[4:8])
		hdr := int64(8)
		switch size {
		case 1:
			if _, err := r.ReadAt(h[8:16], off+8); err != nil {
				return out, err
			}
			size, hdr = int64(binary.BigEndian.Uint64(h[8:16])), 16
		case 0:
			size = end - off
		}
		if size < hdr || off+size > end {
			if typ == "mdat" || typ == "free" || typ == "skip" { // a recording cut short: what is there
				size = end - off
			} else {
				return out, nil
			}
		}
		out = append(out, box{typ, off, size, hdr})
		off += size
	}
	return out, nil
}

// memory boxes
func children(b []byte) map[string][][]byte {
	out := map[string][][]byte{}
	for len(b) >= 8 {
		size := int(binary.BigEndian.Uint32(b))
		typ := string(b[4:8])
		hdr := 8
		if size == 1 && len(b) >= 16 {
			size, hdr = int(binary.BigEndian.Uint64(b[8:])), 16
		} else if size == 0 {
			size = len(b)
		}
		if size < hdr || size > len(b) {
			break
		}
		out[typ] = append(out[typ], b[:size])
		b = b[size:]
	}
	return out
}

func payload(b []byte) []byte {
	if len(b) >= 16 && binary.BigEndian.Uint32(b) == 1 {
		return b[16:]
	}
	if len(b) < 8 {
		return nil
	}
	return b[8:]
}

func first(m map[string][][]byte, typ string) []byte {
	if l := m[typ]; len(l) > 0 {
		return l[0]
	}
	return nil
}

// errShort guards every fixed-size read of a box.
var errShort = fmt.Errorf("%w: a box is too short", ErrFormat)

type rd struct {
	b   []byte
	err bool
}

func (r *rd) n(k int) []byte {
	if r.err || len(r.b) < k {
		r.err = true
		return make([]byte, k)
	}
	v := r.b[:k]
	r.b = r.b[k:]
	return v
}
func (r *rd) u8() uint8   { return r.n(1)[0] }
func (r *rd) u16() uint16 { return binary.BigEndian.Uint16(r.n(2)) }
func (r *rd) u24() uint32 { v := r.n(3); return uint32(v[0])<<16 | uint32(v[1])<<8 | uint32(v[2]) }
func (r *rd) u32() uint32 { return binary.BigEndian.Uint32(r.n(4)) }
func (r *rd) u64() uint64 { return binary.BigEndian.Uint64(r.n(8)) }

// open reads the movie: tracks and every sample's place.
func open(f *os.File) (*movie, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	top, err := boxes(f, 0, st.Size())
	if err != nil && len(top) == 0 {
		return nil, err
	}
	var moovBox *box
	for i := range top {
		if top[i].typ == "moov" {
			moovBox = &top[i]
			break
		}
	}
	if moovBox == nil {
		return nil, fmt.Errorf("%w: no index (moov); the recording may still be running", ErrFormat)
	}
	if moovBox.size > 512<<20 {
		return nil, fmt.Errorf("%w: index too large", ErrFormat)
	}
	raw := make([]byte, moovBox.size)
	if _, err := f.ReadAt(raw, moovBox.off); err != nil {
		return nil, err
	}
	m := &movie{}
	moov := children(payload(raw))
	mv := &rd{b: payload(first(moov, "mvhd"))}
	if v := mv.u8(); v == 1 {
		mv.n(3 + 16)
	} else {
		mv.n(3 + 8)
	}
	m.timescale = mv.u32()
	if mv.err || m.timescale == 0 {
		return nil, errShort
	}
	// samples are believed only as far as the file can hold them (a crafted index must not make SetupMan
	// allocate gigabytes): at most one per byte of the file and maxSamples in all
	budget := min(int64(maxSamples), st.Size())
	byID := map[uint32]*track{}
	for _, tb := range moov["trak"] {
		t, err := readTrak(tb, m.timescale, &budget)
		if err != nil {
			return nil, err
		}
		m.tracks = append(m.tracks, t)
		byID[t.id] = t
	}
	if mvex := first(moov, "mvex"); mvex != nil {
		for _, tx := range children(payload(mvex))["trex"] {
			r := &rd{b: payload(tx)}
			r.n(4)
			id := r.u32()
			r.u32()
			d, s, fl := r.u32(), r.u32(), r.u32()
			if t := byID[id]; t != nil && !r.err {
				t.trex = [3]uint32{d, s, fl}
			}
		}
	}
	// fragments (a fragmented or Hybrid MP4); skipped where the index already lists those samples
	known := map[int64]bool{}
	for _, t := range m.tracks {
		for _, s := range t.samples {
			known[s.off] = true
		}
	}
	next := map[uint32]int64{} // next decode time per track
	for _, t := range m.tracks {
		if n := len(t.samples); n > 0 {
			l := t.samples[n-1]
			next[t.id] = l.dts + int64(l.dur)
		}
	}
	for _, b := range top {
		if b.typ != "moof" || b.size > 64<<20 {
			continue
		}
		mb := make([]byte, b.size)
		if _, err := f.ReadAt(mb, b.off); err != nil {
			break
		}
		if !readMoof(mb, b.off, byID, next, known, &budget) {
			return nil, fmt.Errorf("%w: too many samples", ErrFormat)
		}
	}
	for _, t := range m.tracks {
		if n := len(t.samples); n > 0 {
			if e := t.pts(t.samples[n-1]) + float64(t.samples[n-1].dur)/float64(t.timescale); e > m.end {
				m.end = e
			}
		}
	}
	return m, nil
}

// maxSamples is the most samples (frames and audio blocks) of one file: about 40 hours at 60 fps with audio.
const maxSamples = 10_000_000

func readTrak(tb []byte, movieScale uint32, budget *int64) (*track, error) {
	t := &track{}
	trak := children(payload(tb))
	t.tkhd = first(trak, "tkhd")
	r := &rd{b: payload(t.tkhd)}
	if v := r.u8(); v == 1 {
		r.n(3 + 16)
	} else {
		r.n(3 + 8)
	}
	t.id = r.u32()
	if r.err {
		return nil, errShort
	}
	mdia := children(payload(first(trak, "mdia")))
	r = &rd{b: payload(first(mdia, "mdhd"))}
	if v := r.u8(); v == 1 {
		r.n(3 + 16)
	} else {
		r.n(3 + 8)
	}
	t.timescale = r.u32()
	t.hdlr = first(mdia, "hdlr")
	hr := &rd{b: payload(t.hdlr)}
	hr.n(8)
	t.kind = string(hr.n(4))
	if r.err || hr.err || t.timescale == 0 {
		return nil, errShort
	}
	minf := children(payload(first(mdia, "minf")))
	for _, k := range []string{"vmhd", "smhd", "nmhd", "sthd", "hmhd"} {
		if b := first(minf, k); b != nil {
			t.mhd = b
		}
	}
	t.dinf = first(minf, "dinf")
	if edts := first(trak, "edts"); edts != nil {
		if el := first(children(payload(edts)), "elst"); el != nil {
			r := &rd{b: payload(el)}
			v := r.u8()
			r.n(3)
			n := r.u32()
			for i := uint32(0); i < n && !r.err; i++ {
				var dur uint64
				var mt int64
				if v == 1 {
					dur, mt = r.u64(), int64(r.u64())
				} else {
					dur, mt = uint64(r.u32()), int64(int32(r.u32()))
				}
				r.n(4)
				if mt == -1 {
					t.shift += float64(dur) / float64(movieScale)
					continue
				}
				t.mediaTime = mt
				break
			}
		}
	}
	stbl := children(payload(first(minf, "stbl")))
	t.stsd = first(stbl, "stsd")
	if t.stsd == nil {
		return nil, fmt.Errorf("%w: a track has no sample description", ErrFormat)
	}
	return t, readStbl(t, stbl, budget)
}

// take reserves n samples of the budget.
func take(budget *int64, n uint64) bool {
	if n > uint64(*budget) {
		return false
	}
	*budget -= int64(n)
	return true
}

func readStbl(t *track, stbl map[string][][]byte, budget *int64) error {
	// sizes
	var sizes []uint32
	if b := first(stbl, "stsz"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4)
		fixed, n := r.u32(), r.u32()
		if r.err || (fixed == 0 && uint64(len(r.b)) < 4*uint64(n)) || !take(budget, uint64(n)) {
			return errShort
		}
		sizes = make([]uint32, n)
		for i := range sizes {
			if fixed != 0 {
				sizes[i] = fixed
			} else {
				sizes[i] = r.u32()
			}
		}
		if r.err {
			return errShort
		}
	} else if b := first(stbl, "stz2"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4 + 3)
		field := r.u8()
		n := r.u32()
		bits := uint64(field)
		if field != 4 && field != 8 {
			bits = 16
		}
		if r.err || uint64(len(r.b))*8 < bits*uint64(n) || !take(budget, uint64(n)) {
			return errShort
		}
		sizes = make([]uint32, n)
		for i := range sizes {
			switch field {
			case 4:
				if len(r.b) == 0 {
					return errShort
				}
				v := uint32(r.b[0])
				if i%2 == 0 {
					sizes[i] = v >> 4
				} else {
					sizes[i] = v & 15
					r.n(1)
				}
			case 8:
				sizes[i] = uint32(r.u8())
			default:
				sizes[i] = uint32(r.u16())
			}
		}
	}
	n := len(sizes)
	if n == 0 {
		return nil
	}
	t.samples = make([]sample, n)
	for i := range t.samples {
		t.samples[i].size = sizes[i]
		t.samples[i].sync = true
	}
	// durations and decode times
	if b := first(stbl, "stts"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4)
		k, i := r.u32(), 0
		var dts int64
		for e := uint32(0); e < k && !r.err; e++ {
			c, d := r.u32(), r.u32()
			for j := uint32(0); j < c && i < n; j++ {
				t.samples[i].dur, t.samples[i].dts = d, dts
				dts += int64(d)
				i++
			}
		}
	}
	if b := first(stbl, "ctts"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4)
		k, i := r.u32(), 0
		for e := uint32(0); e < k && !r.err; e++ {
			c, o := r.u32(), int32(r.u32())
			for j := uint32(0); j < c && i < n; j++ {
				t.samples[i].cto = o
				i++
			}
		}
	}
	if b := first(stbl, "stss"); b != nil {
		for i := range t.samples {
			t.samples[i].sync = false
		}
		r := &rd{b: payload(b)}
		r.n(4)
		k := r.u32()
		for e := uint32(0); e < k && !r.err; e++ {
			if s := int(r.u32()); s >= 1 && s <= n {
				t.samples[s-1].sync = true
			}
		}
	}
	// chunk offsets
	var chunks []int64
	if b := first(stbl, "stco"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4)
		k := r.u32()
		for e := uint32(0); e < k && !r.err; e++ {
			chunks = append(chunks, int64(r.u32()))
		}
	} else if b := first(stbl, "co64"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4)
		k := r.u32()
		for e := uint32(0); e < k && !r.err; e++ {
			chunks = append(chunks, int64(r.u64()))
		}
	}
	type sc struct{ first, per uint32 }
	var stsc []sc
	if b := first(stbl, "stsc"); b != nil {
		r := &rd{b: payload(b)}
		r.n(4)
		k := r.u32()
		for e := uint32(0); e < k && !r.err; e++ {
			f, p := r.u32(), r.u32()
			r.u32()
			stsc = append(stsc, sc{f, p})
		}
	}
	if len(chunks) == 0 || len(stsc) == 0 {
		return fmt.Errorf("%w: a track has no chunk table", ErrFormat)
	}
	i := 0
	for c := range chunks {
		per := uint32(0)
		for _, e := range stsc {
			if uint32(c+1) >= e.first {
				per = e.per
			}
		}
		off := chunks[c]
		for j := uint32(0); j < per && i < n; j++ {
			t.samples[i].off = off
			off += int64(t.samples[i].size)
			i++
		}
	}
	t.samples = t.samples[:i]
	return nil
}

// readMoof adds a fragment's samples; false = more samples than the file can hold (a damaged or crafted file).
func readMoof(mb []byte, moofOff int64, byID map[uint32]*track, next map[uint32]int64, known map[int64]bool, budget *int64) bool {
	prevEnd := moofOff
	for _, tf := range children(payload(mb))["traf"] {
		traf := children(payload(tf))
		r := &rd{b: payload(first(traf, "tfhd"))}
		r.u8()
		fl := r.u24()
		id := r.u32()
		t := byID[id]
		if t == nil || r.err {
			continue
		}
		base := prevEnd
		if fl&0x20000 != 0 {
			base = moofOff
		}
		if fl&0x1 != 0 {
			base = int64(r.u64())
		}
		if fl&0x2 != 0 {
			r.u32()
		}
		defDur, defSize, defFlags := t.trex[0], t.trex[1], t.trex[2]
		if fl&0x8 != 0 {
			defDur = r.u32()
		}
		if fl&0x10 != 0 {
			defSize = r.u32()
		}
		if fl&0x20 != 0 {
			defFlags = r.u32()
		}
		dts := next[id]
		if b := first(traf, "tfdt"); b != nil {
			tr := &rd{b: payload(b)}
			if tr.u8() == 1 {
				tr.n(3)
				dts = int64(tr.u64())
			} else {
				tr.n(3)
				dts = int64(tr.u32())
			}
		}
		off := base
		for k, tb := range traf["trun"] {
			tr := &rd{b: payload(tb)}
			tr.u8()
			tfl := tr.u24()
			n := tr.u32()
			if tfl&0x1 != 0 {
				off = base + int64(int32(tr.u32()))
			} else if k == 0 {
				off = base
			}
			firstFlags, hasFirst := uint32(0), false
			if tfl&0x4 != 0 {
				firstFlags, hasFirst = tr.u32(), true
			}
			if k == 0 && n > 0 && known[off] { // already in the index (a finished Hybrid MP4)
				break
			}
			for i := uint32(0); i < n && !tr.err; i++ {
				s := sample{off: off, dur: defDur, size: defSize, dts: dts}
				sfl := defFlags
				if tfl&0x100 != 0 {
					s.dur = tr.u32()
				}
				if tfl&0x200 != 0 {
					s.size = tr.u32()
				}
				if tfl&0x400 != 0 {
					sfl = tr.u32()
				} else if i == 0 && hasFirst {
					sfl = firstFlags
				}
				if tfl&0x800 != 0 {
					s.cto = int32(tr.u32())
				}
				s.sync = sfl&0x10000 == 0
				if tr.err {
					break
				}
				if !take(budget, 1) {
					return false
				}
				t.samples = append(t.samples, s)
				off += int64(s.size)
				dts += int64(s.dur)
			}
		}
		next[id] = dts
		prevEnd = off
	}
	return true
}

// Info describes a recording.
type Info struct {
	Duration time.Duration
	Video    bool
	Audio    bool
	Frames   int
	Keys     int
}

// Probe reads a recording's index.
func Probe(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	m, err := open(f)
	if err != nil {
		return Info{}, err
	}
	in := Info{Duration: secs(m.end)}
	for _, t := range m.tracks {
		switch t.kind {
		case "vide":
			in.Video = true
			in.Frames += len(t.samples)
			for _, s := range t.samples {
				if s.sync {
					in.Keys++
				}
			}
		case "soun":
			in.Audio = true
		}
	}
	return in, nil
}

func secs(s float64) time.Duration { return time.Duration(math.Round(s * 1e9)) }

// Result is what was cut, in the source's timeline: Start is at a keyframe at or before the wanted
// start, End at or after the wanted end.
type Result struct {
	Start, End time.Duration
	Bytes      int64
}

// Cut writes the part of src from about from to about to into dst (a new file; replaced if it exists).
func Cut(src, dst string, from, to time.Duration) (Result, error) {
	f, err := os.Open(src)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	m, err := open(f)
	if err != nil {
		return Result{}, err
	}
	var vid *track
	for _, t := range m.tracks {
		if t.kind == "vide" && len(t.samples) > 0 {
			vid = t
			break
		}
	}
	if vid == nil {
		return Result{}, fmt.Errorf("%w: no video", ErrFormat)
	}
	a, b := from.Seconds(), to.Seconds()
	if b <= a {
		return Result{}, errors.New("the end of the cut is before its start")
	}
	// video: from the last keyframe at or before a, to the first keyframe at or after b (decode order)
	k0 := -1
	for i, s := range vid.samples {
		if s.sync && vid.pts(s) <= a+1e-6 {
			k0 = i
		}
	}
	if k0 < 0 {
		k0 = 0
		for i, s := range vid.samples {
			if s.sync {
				k0 = i
				break
			}
		}
	}
	k1 := len(vid.samples)
	for i := k0 + 1; i < len(vid.samples); i++ {
		if s := vid.samples[i]; s.sync && vid.pts(s) >= b-1e-6 {
			k1 = i
			break
		}
	}
	vs := vid.samples[k0:k1]
	t0 := vid.pts(vs[0])
	t1 := m.end
	if k1 < len(vid.samples) {
		t1 = vid.pts(vid.samples[k1])
	}
	type part struct {
		t       *track
		samples []sample
		media   int64   // first edit's media time
		empty   float64 // seconds of empty edit first
	}
	parts := []part{{t: vid, samples: vs, media: int64(vs[0].cto)}}
	for _, t := range m.tracks {
		if t == vid || t.kind != "soun" || len(t.samples) == 0 {
			continue
		}
		lo := sort.Search(len(t.samples), func(i int) bool { return t.pts(t.samples[i]) >= t0-1e-6 })
		hi := sort.Search(len(t.samples), func(i int) bool { return t.pts(t.samples[i]) >= t1-1e-6 })
		if hi > lo {
			parts = append(parts, part{t: t, samples: t.samples[lo:hi], empty: t.pts(t.samples[lo]) - t0})
		}
	}
	// layout: samples in their order in the source (keeps audio and video interleaved)
	type ref struct {
		p, i int
		off  int64
	}
	var order []ref
	for p, pt := range parts {
		for i, s := range pt.samples {
			order = append(order, ref{p, i, s.off})
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].off < order[j].off })
	newOff := make([][]int64, len(parts))
	for p := range parts {
		newOff[p] = make([]int64, len(parts[p].samples))
	}
	var mdatLen int64
	for _, o := range order {
		newOff[o.p][o.i] = mdatLen
		mdatLen += int64(parts[o.p].samples[o.i].size)
	}

	ftyp := mkbox("ftyp", []byte("isom\x00\x00\x02\x00isomiso2avc1mp41"))
	build := func(base int64) []byte {
		var traks [][]byte
		var maxDur uint64
		var nextID uint32
		for p, pt := range parts {
			t := pt.t
			var mdur uint64
			for _, s := range pt.samples {
				mdur += uint64(s.dur)
			}
			movieDur := uint64(math.Round(float64(mdur) / float64(t.timescale) * float64(m.timescale)))
			emptyDur := uint64(0)
			if pt.empty > 0.0005 {
				emptyDur = uint64(math.Round(pt.empty * float64(m.timescale)))
			}
			if movieDur+emptyDur > maxDur {
				maxDur = movieDur + emptyDur
			}
			if t.id >= nextID {
				nextID = t.id + 1
			}
			offs := make([]int64, len(pt.samples))
			for i := range offs {
				offs[i] = base + newOff[p][i]
			}
			traks = append(traks, trak(t, pt.samples, offs, pt.media, emptyDur, movieDur, mdur))
		}
		body := mvhd(m.timescale, maxDur, nextID)
		for _, tk := range traks {
			body = append(body, tk...)
		}
		return mkbox("moov", body)
	}
	moov := build(0)
	base := int64(len(ftyp)+len(moov)) + 16
	moov = build(base)

	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return Result{}, err
	}
	w := bufio.NewWriterSize(out, 1<<20)
	fail := func(err error) (Result, error) {
		out.Close()
		os.Remove(tmp)
		return Result{}, err
	}
	w.Write(ftyp)
	w.Write(moov)
	var hdr [16]byte
	binary.BigEndian.PutUint32(hdr[0:], 1)
	copy(hdr[4:], "mdat")
	binary.BigEndian.PutUint64(hdr[8:], uint64(mdatLen+16))
	w.Write(hdr[:])
	buf := make([]byte, 0, 1<<20)
	for i := 0; i < len(order); {
		// copy runs of samples that follow each other in the source in one read
		j, start, n := i, order[i].off, int64(0)
		for j < len(order) && order[j].off == start+n && n < 8<<20 {
			n += int64(parts[order[j].p].samples[order[j].i].size)
			j++
		}
		if int64(cap(buf)) < n {
			buf = make([]byte, n)
		}
		buf = buf[:n]
		if _, err := f.ReadAt(buf, start); err != nil {
			return fail(fmt.Errorf("reading the recording: %w", err))
		}
		if _, err := w.Write(buf); err != nil {
			return fail(err)
		}
		i = j
	}
	if err := w.Flush(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return Result{}, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return Result{}, err
	}
	size := int64(len(ftyp)+len(moov)) + 16 + mdatLen
	return Result{Start: secs(t0), End: secs(t1), Bytes: size}, nil
}

func mkbox(typ string, body ...[]byte) []byte {
	n := 8
	for _, b := range body {
		n += len(b)
	}
	out := make([]byte, 8, n)
	binary.BigEndian.PutUint32(out, uint32(n))
	copy(out[4:], typ)
	for _, b := range body {
		out = append(out, b...)
	}
	return out
}

func be32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

func mvhd(scale uint32, dur uint64, nextID uint32) []byte {
	b := make([]byte, 0, 100)
	b = append(b, 1, 0, 0, 0)          // version 1
	b = append(b, make([]byte, 16)...) // created, modified
	b = binary.BigEndian.AppendUint32(b, scale)
	b = binary.BigEndian.AppendUint64(b, dur)
	b = binary.BigEndian.AppendUint32(b, 0x00010000) // rate 1.0
	b = append(b, 0x01, 0x00)                        // volume 1.0
	b = append(b, make([]byte, 10)...)
	for _, v := range []uint32{0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000} {
		b = binary.BigEndian.AppendUint32(b, v)
	}
	b = append(b, make([]byte, 24)...)
	b = binary.BigEndian.AppendUint32(b, nextID)
	return mkbox("mvhd", b)
}

// patchDur copies a tkhd or mdhd box with a new duration.
func patchDur(src []byte, dur uint64, v0at, v1at int) []byte {
	b := append([]byte(nil), src...)
	p := 8
	if binary.BigEndian.Uint32(b) == 1 {
		p = 16
	}
	if len(b) <= p {
		return b
	}
	if b[p] == 1 {
		if len(b) >= p+v1at+8 {
			binary.BigEndian.PutUint64(b[p+v1at:], dur)
		}
	} else if len(b) >= p+v0at+4 {
		if dur > math.MaxUint32 {
			dur = math.MaxUint32
		}
		binary.BigEndian.PutUint32(b[p+v0at:], uint32(dur))
	}
	return b
}

func trak(t *track, ss []sample, offs []int64, media int64, emptyDur, movieDur, mediaDur uint64) []byte {
	tkhd := patchDur(t.tkhd, movieDur+emptyDur, 20, 28)
	// edit list: optional empty edit, then the media from its first presentation time
	el := []byte{1, 0, 0, 0}
	n := uint32(1)
	if emptyDur > 0 {
		n = 2
	}
	el = binary.BigEndian.AppendUint32(el, n)
	if emptyDur > 0 {
		el = binary.BigEndian.AppendUint64(el, emptyDur)
		el = binary.BigEndian.AppendUint64(el, math.MaxUint64) // -1
		el = binary.BigEndian.AppendUint32(el, 0x00010000)
	}
	el = binary.BigEndian.AppendUint64(el, movieDur)
	el = binary.BigEndian.AppendUint64(el, uint64(media))
	el = binary.BigEndian.AppendUint32(el, 0x00010000)
	edts := mkbox("edts", mkbox("elst", el))

	// sample tables
	var stts []byte
	var cnt uint32
	runs := uint32(0)
	for i, s := range ss {
		if i > 0 && s.dur == ss[i-1].dur {
			cnt++
			continue
		}
		if i > 0 {
			stts = binary.BigEndian.AppendUint32(stts, cnt)
			stts = binary.BigEndian.AppendUint32(stts, ss[i-1].dur)
			runs++
		}
		cnt = 1
	}
	stts = binary.BigEndian.AppendUint32(stts, cnt)
	stts = binary.BigEndian.AppendUint32(stts, ss[len(ss)-1].dur)
	runs++
	stbl := [][]byte{t.stsd, mkbox("stts", []byte{0, 0, 0, 0}, be32(runs), stts)}
	hasCTO, neg := false, false
	for _, s := range ss {
		hasCTO = hasCTO || s.cto != 0
		neg = neg || s.cto < 0
	}
	if hasCTO {
		var c []byte
		runs = 0
		for i := 0; i < len(ss); {
			j := i
			for j < len(ss) && ss[j].cto == ss[i].cto {
				j++
			}
			c = binary.BigEndian.AppendUint32(c, uint32(j-i))
			c = binary.BigEndian.AppendUint32(c, uint32(ss[i].cto))
			runs++
			i = j
		}
		v := byte(0)
		if neg {
			v = 1
		}
		stbl = append(stbl, mkbox("ctts", []byte{v, 0, 0, 0}, be32(runs), c))
	}
	allSync := true
	for _, s := range ss {
		allSync = allSync && s.sync
	}
	if !allSync {
		var k []byte
		var nk uint32
		for i, s := range ss {
			if s.sync {
				k = binary.BigEndian.AppendUint32(k, uint32(i+1))
				nk++
			}
		}
		stbl = append(stbl, mkbox("stss", []byte{0, 0, 0, 0}, be32(nk), k))
	}
	sz := make([]byte, 0, 4*len(ss))
	for _, s := range ss {
		sz = binary.BigEndian.AppendUint32(sz, s.size)
	}
	stbl = append(stbl, mkbox("stsz", []byte{0, 0, 0, 0}, be32(0), be32(uint32(len(ss))), sz))
	stbl = append(stbl, mkbox("stsc", []byte{0, 0, 0, 0}, be32(1), be32(1), be32(1), be32(1)))
	co := make([]byte, 0, 8*len(offs))
	for _, o := range offs {
		co = binary.BigEndian.AppendUint64(co, uint64(o))
	}
	stbl = append(stbl, mkbox("co64", []byte{0, 0, 0, 0}, be32(uint32(len(offs))), co))

	minfParts := [][]byte{}
	if t.mhd != nil {
		minfParts = append(minfParts, t.mhd)
	}
	dinf := t.dinf
	if dinf == nil {
		dinf = mkbox("dinf", mkbox("dref", []byte{0, 0, 0, 0}, be32(1), mkbox("url ", []byte{0, 0, 0, 1})))
	}
	minfParts = append(minfParts, dinf, mkbox("stbl", stbl...))
	mdhd := patchDur(t.mdhdOrNew(), mediaDur, 16, 24)
	mdia := mkbox("mdia", mdhd, t.hdlr, mkbox("minf", minfParts...))
	return mkbox("trak", tkhd, edts, mdia)
}

// mdhdOrNew: a fresh mdhd with the track's timescale (language undetermined).
func (t *track) mdhdOrNew() []byte {
	b := []byte{0, 0, 0, 0}
	b = append(b, make([]byte, 8)...)
	b = binary.BigEndian.AppendUint32(b, t.timescale)
	b = binary.BigEndian.AppendUint32(b, 0)
	b = append(b, 0x55, 0xC4, 0, 0) // "und"
	return mkbox("mdhd", b)
}
