package acr

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// editSteps: the settings that can be changed, by their last name, with the size of one − / + step.
// Units as on the game's screens (checked with the owner's screenshots, 2026-11-28). Parts chosen
// from a list (gears, discs, ramps) can't be changed.
var editSteps = map[string]float64{
	"FrontBias": 0.005, "HandbrakeForce": 0.05, "LSDPreload": 5, "LSDFrictionPlates": 1,
	"AdjusterRing": 0.001, "SpringStiffness": 500, "ARBStiffness": 500,
	"TyrePressure": 0.5, "Camber": 0.1, "Toe": 0.0005, "ABS": 1, "TCS": 1,
}

func editStep(key string) float64 { return editSteps[key[strings.LastIndexByte(key, '.')+1:]] }

// EditSetup changes values in one setup record (key → new value). The text keeps the form it had
// ("85.000000" or "6"); every other byte stays. The result is read back and refused unless exactly the
// asked values differ.
func (g *Game) EditSetup(content []byte, edits map[string]string) ([]byte, error) {
	old, err := ReadRecord(content)
	if err != nil {
		return nil, err
	}
	out := content
	for key, text := range edits {
		if editStep(key) == 0 {
			return nil, fmt.Errorf("%s can't be changed", key)
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil || math.IsNaN(v) || math.Abs(v) > 1e7 {
			return nil, fmt.Errorf("%q is not a number SetupMan can write", text)
		}
		cur, found := "", 0
		for _, kv := range old.Values {
			if kv[0] == key {
				cur = kv[1]
				found++
			}
		}
		if found != 1 {
			return nil, fmt.Errorf("%s: no such setting in this setup", key)
		}
		was, err := strconv.ParseFloat(cur, 64)
		if err != nil {
			return nil, fmt.Errorf("%s is not a number in this setup", key)
		}
		if v < 0 && was > 0 && !strings.HasSuffix(key, ".Toe") && !strings.HasSuffix(key, ".Camber") {
			return nil, fmt.Errorf("%s can't be below 0", key)
		}
		val := ""
		if i := strings.IndexByte(cur, '.'); i >= 0 {
			val = strconv.FormatFloat(v, 'f', len(cur)-i-1, 64)
		} else if v == math.Trunc(v) {
			val = strconv.FormatInt(int64(v), 10)
		} else {
			return nil, fmt.Errorf("%s needs a whole number", key)
		}
		a, b := append(fstring(key), fstring(cur)...), append(fstring(key), fstring(val)...)
		if bytes.Count(out, a) != 1 {
			return nil, fmt.Errorf("%s could not be found in the setup", key)
		}
		out = bytes.Replace(out, a, b, 1)
	}
	now, err := ReadRecord(out)
	if err != nil || len(now.Values) != len(old.Values) || now.Name != old.Name || now.Car != old.Car || now.Track != old.Track || !now.Saved.Equal(old.Saved) {
		return nil, errUnsafe
	}
	for i, kv := range now.Values {
		_, asked := edits[kv[0]]
		if kv[0] != old.Values[i][0] || !asked && kv[1] != old.Values[i][1] {
			return nil, errUnsafe
		}
	}
	return out, nil
}

var errUnsafe = errors.New("the change could not be written safely; nothing was changed")

// fstring is an Unreal string: its length with the closing zero, then the text (ASCII).
func fstring(s string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(s)+1))
	return append(append(b, s...), 0)
}

// ReplaceInSave puts a changed record in the place of the old one in the save file. The old record must
// be in the file exactly as it was read (else the game has changed it); the size field follows, and
// the result must hold the same setups, with only this one different.
func (g *Game) ReplaceInSave(save, old, changed []byte) ([]byte, error) {
	before, err := ReadSave(save)
	if err != nil {
		return nil, err
	}
	if _, err := ReadRecord(changed); err != nil {
		return nil, err
	}
	at := bytes.Index(save, []byte("CarSetupsSaveGameData\x00"))
	size := at + len("CarSetupsSaveGameData\x00") // the int64 after the name
	pos := bytes.Index(save, old)
	if len(old) == 0 || pos < size+8 || bytes.Count(save, old) != 1 {
		return nil, errors.New("this setup in AC Rally's save file differs from SetupMan's copy; check the folder again and retry")
	}
	out := append([]byte(nil), save[:pos]...)
	out = append(out, changed...)
	out = append(out, save[pos+len(old):]...)
	n := int64(binary.LittleEndian.Uint64(save[size:]))
	binary.LittleEndian.PutUint64(out[size:], uint64(n+int64(len(changed)-len(old))))
	after, err := ReadSave(out)
	if err != nil || len(after) != len(before) {
		return nil, errUnsafe
	}
	replaced := 0
	for i := range after {
		switch {
		case bytes.Equal(after[i].Raw, before[i].Raw) && !bytes.Equal(before[i].Raw, old):
		case bytes.Equal(before[i].Raw, old) && bytes.Equal(after[i].Raw, changed):
			replaced++
		default:
			return nil, errUnsafe
		}
	}
	if replaced != 1 {
		return nil, errUnsafe
	}
	return out, nil
}

// SaveFileName is the file that holds every setup.
func (g *Game) SaveFileName() string { return SaveFile }
