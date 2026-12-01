package ace

// What a car allows (D-250). The setup file doesn't say it, and the game silently takes the closest value it allows.
// Only what was seen in the game: the MX-5's camber from the owner, equal to where the sliders stand on their
// screenshots (-2.6 at 43 % and -3.0 at 29 % of -3.8 ... -1).

import "strings"

// ranges: car (as file value 9 begins) → setting → lowest and highest value.
var ranges = map[string]map[string][2]float64{
	"ks_mazda_mx5_nd_cup": {"4{w}.2": {-3.8, -1}},
}

// rangeOf is what the car of a setup allows for a value (ok false: not known).
func rangeOf(preset, path string) (r [2]float64, ok bool) {
	if m := reWheel.FindStringSubmatch(path); m != nil {
		path = m[1] + "{w}." + m[3]
	}
	for car, s := range ranges {
		if strings.HasPrefix(preset, car+"_preset") {
			r, ok = s[path]
			return
		}
	}
	return
}

func presetOf(vals []pbValue) string {
	for _, v := range vals {
		if v.path == "9" && !v.isNum {
			return v.text
		}
	}
	return ""
}
