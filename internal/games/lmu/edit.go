package lmu

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"setupman/internal/setup"
)

// Changing LMU setups (D-263 step 4, D-271). The file holds the step of each setting; the game reads that
// number and ignores the text after "//", which it writes again whenever it saves the setup. SetupMan
// changes only the steps asked for, writes the game's text for the new step when it knows it (learned from
// the car's setups, steptexts.go) and otherwise leaves the text out. Every other byte stays as it was.

// EditSetup changes steps in an LMU setup file (field path → new step).
func (g *Game) EditSetup(content []byte, edits map[string]string) ([]byte, error) {
	before, err := Parse(content)
	if err != nil {
		return nil, err
	}
	car := carID(before)
	byPath := map[string]setup.Field{}
	for _, f := range before {
		byPath[f.Path] = f
	}
	want := map[string]int{}
	for path, text := range edits {
		f, ok := byPath[path]
		if !ok || !changeable(f) {
			return nil, fmt.Errorf("%s can't be changed", path)
		}
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 0 || n > 10000 {
			return nil, fmt.Errorf("%q is not a step SetupMan can write (a whole number from 0)", text)
		}
		want[path] = n
	}
	// the new lines: step and, where known, the game's text for it
	lines := map[string]string{}
	for path, n := range want {
		f := byPath[path]
		lines[path] = strconv.Itoa(n)
		if txt := g.texts.text(car, f, n); txt != "" {
			lines[path] += "//" + txt
		}
	}
	// FuelCapacitySetting's text is the fuel: fuel ratio × virtual energy (always step 0)
	if _, a := want["GENERAL.FuelSetting"]; a || hasKey(want, "GENERAL.VirtualEnergySetting") {
		if f, ok := byPath["GENERAL.FuelCapacitySetting"]; ok {
			lines[f.Path] = f.Value
			if txt := fuelText(f.Shown, newText(lines, byPath, "GENERAL.FuelSetting"), newText(lines, byPath, "GENERAL.VirtualEnergySetting"),
				byPath["GENERAL.FuelSetting"].Shown, byPath["GENERAL.VirtualEnergySetting"].Shown); txt != "" {
				lines[f.Path] += "//" + txt
			}
		}
	}

	var out bytes.Buffer
	sec := header
	done := map[string]bool{}
	rest := content
	for len(rest) > 0 {
		line := rest
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line, rest = rest[:i+1], rest[i+1:]
		} else {
			rest = nil
		}
		body := strings.TrimRight(string(line), "\r\n")
		end := string(line[len(body):]) // the line's own ending, kept
		t := strings.TrimSpace(strings.TrimPrefix(body, "\xef\xbb\xbf"))
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			sec = strings.ToUpper(strings.TrimSpace(t[1 : len(t)-1]))
		} else if key, _, ok := strings.Cut(t, "="); ok && !strings.HasPrefix(t, "//") {
			path := sec + "." + strings.TrimSpace(key)
			if v, ok := lines[path]; ok && !done[path] {
				i := strings.Index(body, "=")
				body = body[:i+1] + v
				done[path] = true
			}
		}
		out.WriteString(body + end)
	}
	for path := range lines {
		if !done[path] {
			return nil, errors.New("the change could not be written safely; nothing was changed")
		}
	}

	// read back: exactly the asked steps differ, everything else is the same
	after, err := Parse(out.Bytes())
	if err != nil || len(after) != len(before) {
		return nil, errors.New("the change could not be written safely; nothing was changed")
	}
	for i, a := range after {
		b := before[i]
		n, changed := want[a.Path]
		ok := a.Path == b.Path && a.Kind == b.Kind
		switch {
		case changed:
			ok = ok && a.Num == float64(n)
		case a.Path == "GENERAL.FuelCapacitySetting":
			ok = ok && a.Value == b.Value
		default:
			ok = ok && a.Value == b.Value && a.Shown == b.Shown
		}
		if !ok {
			return nil, errors.New("the change could not be written safely; nothing was changed")
		}
	}
	return out.Bytes(), nil
}

func hasKey(m map[string]int, k string) bool { _, ok := m[k]; return ok }

// newText is a setting's text after the change ("" = unknown).
func newText(lines map[string]string, byPath map[string]setup.Field, path string) string {
	if v, ok := lines[path]; ok {
		_, txt, _ := strings.Cut(v, "//")
		return txt
	}
	return byPath[path].Shown
}

// fuelText works out FuelCapacitySetting's text ("84.0l (33.1 laps)") for a new fuel ratio ("0.84") or
// virtual energy ("100% (32.6 laps)"): litres = ratio × energy %, laps in proportion to the litres.
// "" when a value isn't known.
func fuelText(old, ratio, energy, oldRatio, oldEnergy string) string {
	r, e := firstNumber(ratio), firstNumber(energy)
	or, oe := firstNumber(oldRatio), firstNumber(oldEnergy)
	form, nums := numbersOf(old)
	if r < 0 || e < 0 || or <= 0 || oe <= 0 || len(nums) == 0 {
		return ""
	}
	litres := r * e
	scale := litres / (or * oe)
	i := 0
	return reMarker.ReplaceAllStringFunc(form, func(string) string {
		n := nums[i]
		v := n.v * scale
		if i == 0 {
			v = litres
		}
		i++
		return formatNumber(v, n.decimals, n.thousands)
	})
}

// firstNumber is the first number in a text, -1 when there is none.
func firstNumber(s string) float64 {
	_, nums := numbersOf(s)
	if len(nums) == 0 {
		return -1
	}
	return nums[0].v
}
