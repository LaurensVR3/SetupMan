package lmu

import (
	"bufio"
	"bytes"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"setupman/internal/setup"
)

// An LMU setup is an rFactor 2 style .svm text file (D-263): a few header lines, then one [SECTION] per
// part of the car with Key=<number>//<value as the game shows it>, e.g.
//
//	VehicleClassSetting="Porsche_963 Hypercar"
//	UpgradeSetting=(0,0,0,0)
//	//VEH=…\963_2023.VEH
//	//Note: settings commented out if using the default
//
//	[GENERAL]
//	FuelSetting=87//88L (22.8laps)
//	[FRONTLEFT]
//	CamberSetting=33//-2.4 deg
//
// The number is a step (click) of the setting. A line that starts with "//" is a setting the car can't
// change, or that uses the default: it is shown with the hidden settings, never changed.
//
// To be checked against real files of the owner's install (D-263 step 1).

// header is the section name SetupMan gives the lines before the first [SECTION].
const header = "HEADER"

// Parse reads an LMU setup file.
func Parse(raw []byte) ([]setup.Field, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var fields []setup.Field
	sec := header
	hasClass := false
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if line[0] == '[' {
			if !strings.HasSuffix(line, "]") {
				return nil, errors.New("not an LMU setup file")
			}
			sec = strings.ToUpper(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		off := strings.HasPrefix(line, "//")
		body := strings.TrimSpace(strings.TrimPrefix(line, "//"))
		key, rest, ok := strings.Cut(body, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " :") {
			if off {
				continue // a remark such as "//Note: settings commented out if using the default"
			}
			return nil, errors.New("not an LMU setup file")
		}
		val, shown := rest, ""
		if !strings.HasPrefix(strings.TrimSpace(rest), `"`) { // a quoted text may hold "//"
			if i := strings.Index(rest, "//"); i >= 0 {
				val, shown = rest[:i], strings.TrimSpace(rest[i+2:])
			}
		}
		val = strings.TrimSpace(val)
		if sec == header && key == "VehicleClassSetting" && !off {
			hasClass = true
		}
		fields = append(fields, makeField(sec, key, val, shown, off))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !hasClass {
		return nil, errors.New("not an LMU setup file (no VehicleClassSetting line)")
	}
	return fields, nil
}

// carClass returns the VehicleClassSetting text: the car's id ("" if none).
func carClass(fields []setup.Field) string {
	for _, f := range fields {
		if f.Path == header+".VehicleClassSetting" {
			return strings.Trim(f.Value, `"`)
		}
	}
	return ""
}

var wheels = map[string]struct{ short, col string }{
	"FRONTLEFT":  {"FL", "Left front"},
	"FRONTRIGHT": {"FR", "Right front"},
	"REARLEFT":   {"RL", "Left rear"},
	"REARRIGHT":  {"RR", "Right rear"},
}

func makeField(sec, key, val, shown string, off bool) setup.Field {
	f := setup.Field{Path: sec + "." + key, Value: val, Shown: shown}
	if n, err := strconv.ParseFloat(val, 64); err == nil {
		f.Num = n
		f.Kind = "float"
		if _, err := strconv.ParseInt(val, 10, 64); err == nil {
			f.Kind = "int"
		}
	} else {
		f.Kind = "string"
	}
	f.Label, f.Section = describe(sec, key)
	if w, ok := wheels[sec]; ok {
		f.Row, f.Col = f.Label, w.col
		f.Label += " " + w.short
	}
	fixed := off || strings.EqualFold(shown, "N/A") || strings.Contains(strings.ToLower(shown), "non-adjustable")
	switch {
	case sec == header || sec == "BASIC" || key == "Notes" || key == "Symmetric":
		// car, upgrades, the game's simple setup sliders, the notes and the symmetric switch: not part of the setup's values
		f.Excluded, f.Hidden, f.NoEdit = true, true, true
	case fixed:
		f.Excluded, f.Hidden, f.NoEdit = true, true, true
	}
	return f
}

// Readable names for the usual settings; anything else gets a name made from its key.
var names = map[string]struct{ label, section string }{
	"FuelSetting":                   {"Fuel", "Strategy"},
	"NumPitstopsSetting":            {"Pit stops", "Strategy"},
	"FWSetting":                     {"Front wing", "Aero balance"},
	"RWSetting":                     {"Rear wing", "Aero balance"},
	"WaterRadiatorSetting":          {"Radiator", "Aero balance"},
	"OilRadiatorSetting":            {"Oil cooler", "Aero balance"},
	"BrakeDuctSetting":              {"Brake duct front", "Aero balance"},
	"BrakeDuctRearSetting":          {"Brake duct rear", "Aero balance"},
	"FrontAntiSwaySetting":          {"Anti-roll bar front", "Mechanical balance"},
	"RearAntiSwaySetting":           {"Anti-roll bar rear", "Mechanical balance"},
	"FrontToeInSetting":             {"Toe front", "Alignment"},
	"RearToeInSetting":              {"Toe rear", "Alignment"},
	"FrontCasterSetting":            {"Caster", "Alignment"},
	"SteerLockSetting":              {"Steering lock", "Electronics"},
	"RearBrakeSetting":              {"Brake bias", "Mechanical balance"},
	"BrakePressureSetting":          {"Brake pressure", "Mechanical balance"},
	"TractionControlMapSetting":     {"TC", "Electronics"},
	"AntilockBrakeSystemMapSetting": {"ABS", "Electronics"},
	"RevLimitSetting":               {"Rev limit", "Electronics"},
	"EngineMixtureSetting":          {"Engine mixture", "Electronics"},
	"EngineBrakingMapSetting":       {"Engine braking", "Electronics"},
	"FinalDriveSetting":             {"Final drive", "Drivetrain"},
	"DiffPowerSetting":              {"Differential power", "Drivetrain"},
	"DiffCoastSetting":              {"Differential coast", "Drivetrain"},
	"DiffPreloadSetting":            {"Differential preload", "Drivetrain"},
	"CamberSetting":                 {"Camber", "Alignment"},
	"PressureSetting":               {"Tyre pressure", "Tyres"},
	"CompoundSetting":               {"Tyre compound", "Tyres"},
	"PackerSetting":                 {"Packers", "Mechanical balance"},
	"SpringSetting":                 {"Spring rate", "Mechanical balance"},
	"RideHeightSetting":             {"Ride height", "Mechanical balance"},
	"SlowBumpSetting":               {"Slow bump", "Dampers"},
	"FastBumpSetting":               {"Fast bump", "Dampers"},
	"SlowReboundSetting":            {"Slow rebound", "Dampers"},
	"FastReboundSetting":            {"Fast rebound", "Dampers"},
	"BrakeDiscSetting":              {"Brake disc", "Mechanical balance"},
	"BrakePadSetting":               {"Brake pads", "Mechanical balance"},
}

// Sections of the file and where their other settings go.
var sections = map[string]string{
	"GENERAL": "Strategy", "LEFTFENDER": "Aero balance", "RIGHTFENDER": "Aero balance", "FRONTWING": "Aero balance",
	"REARWING": "Aero balance", "BODYAERO": "Aero balance", "SUSPENSION": "Mechanical balance",
	"CONTROLS": "Electronics", "ENGINE": "Electronics", "DRIVELINE": "Drivetrain",
	"FRONTLEFT": "Mechanical balance", "FRONTRIGHT": "Mechanical balance",
	"REARLEFT": "Mechanical balance", "REARRIGHT": "Mechanical balance",
}

func describe(sec, key string) (label, section string) {
	if sec == header {
		return words(key), "Car"
	}
	if n, ok := names[key]; ok {
		return n.label, n.section
	}
	if s, ok := sections[sec]; ok {
		return words(key), s
	}
	return words(key), "Other"
}

// words turns "Pitstop1Setting" into "Pitstop 1", "GearAutoUpShiftSetting" into "Gear auto up shift".
func words(key string) string {
	key = strings.TrimSuffix(key, "Setting")
	var b strings.Builder
	prev := rune(0)
	for i, r := range key { // prev is the letter as written, so "FW" stays one word
		if i > 0 && (unicode.IsUpper(r) && !unicode.IsUpper(prev) || unicode.IsDigit(r) && !unicode.IsDigit(prev)) {
			b.WriteByte(' ')
		}
		if i > 0 && unicode.IsUpper(r) && !unicode.IsUpper(prev) {
			prev, r = r, unicode.ToLower(r)
		} else {
			prev = r
		}
		b.WriteRune(r)
	}
	return b.String()
}
