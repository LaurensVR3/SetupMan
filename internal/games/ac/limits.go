package ac

// The limits of an AC car come from its setup.ini, like the real values (D-141, D-253): the installed game's own
// numbers, mods included.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"setupman/internal/setup"
)

// stored is a setting's limits and step in the numbers the setup file holds (ok false: none).
func (r acRange) stored() (lo, hi, step float64, ok bool) {
	if r.ratios || !r.hasMax || r.max < r.min || r.step <= 0 {
		return 0, 0, 0, false
	}
	switch r.mode {
	case 1:
		return math.Round(r.min / r.step), math.Round(r.max / r.step), 1, true
	case 2:
		return 0, math.Round((r.max - r.min) / r.step), 1, true
	}
	return r.min, r.max, r.step, true
}

func applyLimits(fields []setup.Field, ranges map[string]acRange) {
	for i := range fields {
		f := &fields[i]
		r, ok := ranges[f.Path]
		if !ok || !f.IsNumber() || f.Excluded {
			continue
		}
		lo, hi, step, ok := r.stored()
		if !ok {
			continue
		}
		if r.mode == 0 && strings.HasPrefix(f.Path, "CAMBER") { // degrees; the setup file has tenths
			lo, hi, step = math.Round(lo*10), math.Round(hi*10), math.Round(step*10)
		}
		f.Range = []float64{lo, hi}
		f.RangeSoft = strings.HasPrefix(f.Path, "FUEL") // the game itself saves less than the minimum
		if step > 1 && step == math.Trunc(step) {
			f.ClickStep = step
		}
	}
}

// checkLimits refuses what the car doesn't allow.
func (g *Game) checkLimits(content []byte, edits map[string]string) error {
	fields, err := g.ParseSetup(content)
	if err != nil {
		return err
	}
	for _, f := range fields {
		text, changed := edits[f.Path]
		if !changed || len(f.Range) != 2 || f.RangeSoft {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil {
			return errors.New(f.Label + ": " + strconv.Quote(text) + " is not a number")
		}
		if v < f.Range[0] || v > f.Range[1] {
			show := func(x float64) string {
				if f.Real {
					x = f.Offset + x*f.Step
				}
				return strings.TrimSpace(strconv.FormatFloat(math.Round(x*1000)/1000, 'f', -1, 64) + " " + f.Unit)
			}
			return fmt.Errorf("%s must be between %s and %s for this car", f.Label, show(f.Range[0]), show(f.Range[1]))
		}
	}
	return nil
}
