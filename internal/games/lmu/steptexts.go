package lmu

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"setupman/internal/setup"
)

// The game's text for each step of a setting (D-271). An LMU setup file holds the step of every setting and
// the text the game showed for it ("CamberSetting=24//-2.0 °"), never the text of other steps. SetupMan
// learns the texts from every setup of a car it reads. Most of LMU's settings go up by the same amount per
// step (the car's files give a minimum, a step size and a count), so two steps with numbers in the same
// form give every other step of that form: -2.0 ° at step 24 and -1.6 ° at step 28 make step 26 -1.8 °.
// Left and right wheels of one axle share their texts.

type stepTable struct {
	byForm map[string]map[int]string // the text with its numbers taken out → step → text
	latest map[int]string            // step → the text seen last, of any form
}

// stepTexts holds what is learned: car id + "|" + setting (axle, not wheel) → stepTable.
type stepTexts struct {
	mu sync.Mutex
	m  map[string]*stepTable
}

// axlePath gives both wheels of an axle one key: "FRONTLEFT.CamberSetting" → "FRONT.CamberSetting".
func axlePath(path string) string {
	sec, key, ok := strings.Cut(path, ".")
	if !ok {
		return path
	}
	switch sec {
	case "FRONTLEFT", "FRONTRIGHT":
		sec = "FRONT"
	case "REARLEFT", "REARRIGHT":
		sec = "REAR"
	}
	return sec + "." + key
}

// changeable: a setting SetupMan lets the user change (its step can be written).
func changeable(f setup.Field) bool { return f.Kind == "int" && !f.Excluded && !f.NoEdit }

// learn stores the texts of one setup of a car.
func (s *stepTexts) learn(car string, fields []setup.Field) {
	if car == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]*stepTable{}
	}
	for _, f := range fields {
		if !changeable(f) || f.Shown == "" || f.Num < 0 || f.Num > 10000 {
			continue
		}
		k := car + "|" + axlePath(f.Path)
		t := s.m[k]
		if t == nil {
			t = &stepTable{byForm: map[string]map[int]string{}, latest: map[int]string{}}
			s.m[k] = t
		}
		step := int(f.Num)
		form, _ := numbersOf(f.Shown)
		if t.byForm[form] == nil {
			t.byForm[form] = map[int]string{}
		}
		t.byForm[form][step] = f.Shown
		t.latest[step] = f.Shown
	}
}

// text returns the game's text for a step of a setting, in the form of the text it has now ("" = unknown).
func (s *stepTexts) text(car string, f setup.Field, step int) string {
	if step == int(f.Num) && f.Shown != "" {
		return f.Shown
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.m[car+"|"+axlePath(f.Path)]
	if t == nil {
		return ""
	}
	if txt, ok := t.latest[step]; ok {
		return txt
	}
	for _, form := range t.forms(f.Shown) {
		if fit := fitForm(t.byForm[form]); fit != nil {
			return fit.text(step)
		}
	}
	return ""
}

// all returns the known and worked-out texts of a setting's steps, for the setup page.
func (s *stepTexts) all(car string, f setup.Field) map[int]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.m[car+"|"+axlePath(f.Path)]
	if t == nil {
		return nil
	}
	out := map[int]string{}
	for _, form := range t.forms(f.Shown) {
		if fit := fitForm(t.byForm[form]); fit != nil {
			lo, hi := fit.lo, fit.hi
			if c := int(f.Num); c > hi {
				hi = c
			}
			span := hi - lo
			if span < 10 {
				span = 10
			}
			hi += span
			if hi > 300 {
				hi = 300
			}
			for st := 0; st <= hi; st++ {
				out[st] = fit.text(st)
			}
			break
		}
	}
	for st, txt := range t.latest {
		out[st] = txt
	}
	if len(out) <= 1 {
		return nil // only the step it has: nothing to add
	}
	return out
}

// forms lists the forms to work a text out from: the setting's own form first (same language), then the
// others with the most known steps first.
func (t *stepTable) forms(own string) []string {
	ownForm, _ := numbersOf(own)
	out := []string{}
	if _, ok := t.byForm[ownForm]; ok && own != "" {
		out = append(out, ownForm)
	}
	var rest []string
	for form := range t.byForm {
		if form != ownForm || own == "" {
			rest = append(rest, form)
		}
	}
	for i := 1; i < len(rest); i++ { // most steps first; equal: by text, so the choice is always the same
		for j := i; j > 0; j-- {
			a, b := rest[j-1], rest[j]
			if len(t.byForm[b]) > len(t.byForm[a]) || len(t.byForm[b]) == len(t.byForm[a]) && b < a {
				rest[j-1], rest[j] = b, a
			}
		}
	}
	return append(out, rest...)
}

// A number in a text: "-2.0", "0.125", "9,400" (a thousands comma).
var reNumber = regexp.MustCompile(`-?\d{1,3}(?:,\d{3})+(?:\.\d+)?|-?\d+(?:\.\d+)?`)

type number struct {
	v         float64
	decimals  int
	thousands bool // written with a thousands comma
}

// numbersOf splits a text into its form (numbers replaced by a marker) and its numbers.
func numbersOf(s string) (string, []number) {
	var nums []number
	form := reNumber.ReplaceAllStringFunc(s, func(m string) string {
		n := number{thousands: strings.Contains(m, ",")}
		m = strings.ReplaceAll(m, ",", "")
		if i := strings.IndexByte(m, '.'); i >= 0 {
			n.decimals = len(m) - i - 1
		}
		n.v, _ = strconv.ParseFloat(m, 64)
		nums = append(nums, n)
		return "\x00"
	})
	return form, nums
}

// formFit: every number of a form as start + step × size, checked against every known step.
type formFit struct {
	form   string
	start  []float64
	size   []float64
	dec    []int
	thou   []bool
	lo, hi int // the lowest and highest known step
}

// fitForm works out a form's numbers from its known steps; nil when it has none, fewer than two steps, or
// when one known text doesn't fit (the setting doesn't go up evenly).
func fitForm(texts map[int]string) *formFit {
	if len(texts) < 2 {
		return nil
	}
	lo, hi := math.MaxInt, math.MinInt
	for st := range texts {
		lo, hi = min(lo, st), max(hi, st)
	}
	form, a := numbersOf(texts[lo])
	_, b := numbersOf(texts[hi])
	if len(a) == 0 || len(a) != len(b) {
		return nil
	}
	type point struct {
		step int
		v    float64
	}
	pts := make([][]point, len(a))
	f := &formFit{form: form, lo: lo, hi: hi, dec: make([]int, len(a)), thou: make([]bool, len(a))}
	for st, txt := range texts {
		_, nums := numbersOf(txt)
		if len(nums) != len(a) {
			return nil
		}
		for i, n := range nums {
			pts[i] = append(pts[i], point{st, n.v})
			f.dec[i] = max(f.dec[i], n.decimals)
			f.thou[i] = f.thou[i] || n.thousands
		}
	}
	for i := range a {
		e := 0.5*math.Pow10(-f.dec[i]) + 1e-9 // the texts are rounded: each number is within e of the real one
		// starts allows the start values that fit every known text with this size: [from, to], empty when from > to
		starts := func(size float64) (from, to float64) {
			from, to = math.Inf(-1), math.Inf(1)
			for _, p := range pts[i] {
				from = max(from, p.v-e-size*float64(p.step))
				to = min(to, p.v+e-size*float64(p.step))
			}
			return from, to
		}
		span := float64(hi - lo)
		naive := (b[i].v - a[i].v) / span
		minSize, maxSize := (b[i].v-a[i].v-2*e)/span, (b[i].v-a[i].v+2*e)/span
		// The car's files give a step size that is a round number: a whole number of the text's last decimal
		// (camber 0.1), else a half, quarter, eighth or sixteenth of the decimal before it (toe 0.0625 shown as
		// 0.063, brake bias 0.25 shown as 46.8). The closest round size that fits every text wins; the rounded
		// texts alone would give 0.0627 for that toe.
		grids := []float64{math.Pow10(-f.dec[i])}
		for n := 1; n <= 4; n++ {
			grids = append(grids, math.Pow10(1-f.dec[i])/math.Pow(2, float64(n)))
		}
		size, found := naive, false
		for _, g := range grids {
			first, last := math.Ceil(minSize/g-1e-9), math.Floor(maxSize/g+1e-9)
			if last < first || last-first > 1000 {
				continue
			}
			best := math.Inf(1)
			for k := first; k <= last; k++ {
				if from, to := starts(k * g); to-from > e/100 && math.Abs(k*g-naive) < math.Abs(best-naive) {
					best = k * g
				}
			}
			if !math.IsInf(best, 1) {
				size, found = best, true
				break
			}
		}
		from, to := starts(size)
		if !found && to-from <= e/100 {
			return nil // the setting doesn't go up evenly
		}
		// the start (step 0) is a round number too where one fits: toe -1.0 °, not -0.99975
		start := (from + to) / 2
		for _, g := range grids {
			if k := math.Round(start / g); k*g >= from && k*g <= to {
				start = k * g
				break
			}
			if k := math.Ceil(from / g); k*g <= to {
				start = k * g
				break
			}
		}
		f.size = append(f.size, size)
		f.start = append(f.start, start)
	}
	return f
}

// text writes a step's text in the form's way.
func (f *formFit) text(step int) string {
	i := 0
	return reMarker.ReplaceAllStringFunc(f.form, func(string) string {
		v := f.start[i] + f.size[i]*float64(step)
		s := formatNumber(v, f.dec[i], f.thou[i])
		i++
		return s
	})
}

var reMarker = regexp.MustCompile("\x00")

func formatNumber(v float64, dec int, thousands bool) string {
	// halves away from zero, as the game writes them (toe 0.0625 shows as "0.063")
	s := strconv.FormatFloat(v+math.Copysign(1e-9, v), 'f', dec, 64)
	if strings.Trim(s, "-0.") == "" {
		s = strings.TrimPrefix(s, "-") // no "-0.0"
	}
	if !thousands {
		return s
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if frac != "" {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}
