package ace

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// editSteps: the settings that can be changed, with the size of one − / + step. Only settings whose
// meaning is certain (the owner's screenshots, D-213; the others wait for Q-G3). Values are real units.
var editSteps = map[string]float64{
	"1.1[0]": 100, "1.1[1]": 100, "1.2": 0.1, "1.3.1": 0.1, "1.3.2": 1, "1.4.1": 0.05, "1.4.2": 0.05, "1.4.3": 5,
	"2{w}.1": 1000, "3{w}.1": 1, "3{w}.3": 1,
	"4{w}.1": 0.1, "4{w}.2": 0.1, "4{w}.3": 0.01,
	"5.1": 1, "5.2": 1, "5.3": 1, "5.5": 1, "6.2": 1, "6.3": 1, "6.5": 1, "7.1": 1,
}

// editStep returns the step of a setting (0 = can't be changed).
func editStep(path string) float64 {
	if s, ok := editSteps[path]; ok {
		return s
	}
	if m := reWheel.FindStringSubmatch(path); m != nil {
		return editSteps[m[1]+"{w}."+m[3]]
	}
	return 0
}

// signed: settings that can be below zero.
func signed(path string) bool {
	k, _, _ := lookup(path)
	return k.label == "Camber" || k.label == "Toe"
}

// EditSetup changes values in an AC EVO setup file (path → new value). Everything else keeps its bytes;
// the result is read back, and refused unless exactly the asked values differ. A value the file
// doesn't have (it is 0, or the car has no such setting) can't be changed.
func (g *Game) EditSetup(content []byte, edits map[string]string) ([]byte, error) {
	var before []pbValue
	if err := decode(content, "", 0, &before); err != nil {
		return nil, err
	}
	want := map[string]float64{}
	for path, text := range edits {
		if editStep(path) == 0 {
			return nil, fmt.Errorf("%s can't be changed", path)
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil || math.IsNaN(v) || math.Abs(v) > 1e7 {
			return nil, fmt.Errorf("%q is not a number SetupMan can write", text)
		}
		want[path] = v
	}
	preset := presetOf(before)
	for path, v := range want {
		l, exact, ok := limitOf(preset, path)
		if !ok || !exact || !l.ok() || l.allows(v) {
			continue
		}
		name := makeField(pbValue{path: path, isNum: true}).Label
		if len(l.Values) > 0 {
			return nil, fmt.Errorf("%s must be one of %s for this car", name, strings.Trim(strings.ReplaceAll(fmt.Sprint(l.Values), " ", ", "), "[]"))
		}
		return nil, fmt.Errorf("%s must be between %g and %g for this car", name, l.Min, l.Max)
	}
	for _, b := range before {
		l, _, known := limitOf(preset, b.path)
		if v, ok := want[b.path]; ok && b.num > 0 && v < 0 && !signed(b.path) && !(known && l.ok() && l.allows(v)) {
			return nil, fmt.Errorf("%s can't be below 0", b.path)
		}
	}
	done := map[string]bool{}
	out, err := reencode(content, "", 0, want, done)
	if err != nil {
		return nil, err
	}
	for path := range want {
		if !done[path] {
			return nil, errors.New("this setup has no value for one of the changed settings (it is 0 or the car doesn't have it); set it in the game first")
		}
	}
	var after []pbValue
	if err := decode(out, "", 0, &after); err != nil || len(after) != len(before) {
		return nil, errors.New("the change could not be written safely; nothing was changed")
	}
	for i, a := range after {
		b := before[i]
		v, changed := want[a.path]
		same := a.path == b.path && a.isNum == b.isNum && a.text == b.text
		if !same || changed && math.Abs(a.num-v) > math.Abs(v)*1e-6+1e-9 || !changed && a.num != b.num {
			return nil, errors.New("the change could not be written safely; nothing was changed")
		}
	}
	return out, nil
}

// reencode copies one message with the wanted values replaced. It walks the message as decode does, so
// the paths are the same. Untouched fields are copied byte for byte.
func reencode(b []byte, prefix string, depth int, want map[string]float64, done map[string]bool) ([]byte, error) {
	if depth > 8 {
		return nil, errFormat
	}
	type item struct {
		field, wire uint64
		raw         []byte // the whole field, tag included
		data        []byte // its value
	}
	var items []item
	count := map[uint64]int{}
	for len(b) > 0 {
		start := b
		tag, n := uvarint(b)
		if n == 0 || tag>>3 == 0 {
			return nil, errFormat
		}
		b = b[n:]
		it := item{field: tag >> 3, wire: tag & 7}
		size := 0
		switch it.wire {
		case 0:
			if _, size = uvarint(b); size == 0 {
				return nil, errFormat
			}
		case 1:
			size = 8
		case 5:
			size = 4
		case 2:
			l, n := uvarint(b)
			if n == 0 || uint64(len(b)-n) < l {
				return nil, errFormat
			}
			b, size = b[n:], int(l)
		default:
			return nil, errFormat
		}
		if len(b) < size {
			return nil, errFormat
		}
		it.data, b = b[:size], b[size:]
		it.raw = start[:len(start)-len(b)]
		count[it.field]++
		items = append(items, it)
	}
	var out bytes.Buffer
	seen := map[uint64]int{}
	for _, it := range items {
		p := prefix + strconv.FormatUint(it.field, 10)
		if count[it.field] > 1 {
			p += "[" + strconv.Itoa(seen[it.field]) + "]"
		}
		seen[it.field]++
		v, change := want[p]
		tag := binary.AppendUvarint(nil, it.field<<3|it.wire)
		switch {
		case it.wire == 0 && change:
			if v < 0 || v != math.Trunc(v) {
				return nil, fmt.Errorf("%s needs a whole number", p)
			}
			out.Write(binary.AppendUvarint(tag, uint64(v)))
			done[p] = true
		case it.wire == 1 && change:
			out.Write(binary.LittleEndian.AppendUint64(tag, math.Float64bits(v)))
			done[p] = true
		case it.wire == 5 && change:
			out.Write(binary.LittleEndian.AppendUint32(tag, math.Float32bits(float32(v))))
			done[p] = true
		case it.wire == 2 && !printable(it.data) && under(p, want):
			var sub []pbValue
			var data []byte
			if decode(it.data, p+".", depth+1, &sub) == nil {
				var err error
				if data, err = reencode(it.data, p+".", depth+1, want, done); err != nil {
					return nil, err
				}
			} else if len(it.data)%4 == 0 { // packed floats
				data = append([]byte(nil), it.data...)
				for i := 0; i+4 <= len(data); i += 4 {
					q := p + "[" + strconv.Itoa(i/4) + "]"
					if v, ok := want[q]; ok {
						binary.LittleEndian.PutUint32(data[i:], math.Float32bits(float32(v)))
						done[q] = true
					}
				}
			} else {
				return nil, errFormat
			}
			out.Write(binary.AppendUvarint(tag, uint64(len(data))))
			out.Write(data)
		default:
			out.Write(it.raw)
		}
	}
	return out.Bytes(), nil
}

// under: one of the wanted values is inside p.
func under(p string, want map[string]float64) bool {
	for q := range want {
		if strings.HasPrefix(q, p+".") || strings.HasPrefix(q, p+"[") {
			return true
		}
	}
	return false
}
