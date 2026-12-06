package lmu

import (
	"bufio"
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"setupman/internal/setup"
)

// An LMU setup is a .svm text file (D-263), checked on files saved by LMU 2026: a header, then one
// [SECTION] per part of the car with Key=<step>//<value as the game shows it>:
//
//	VehicleClassSetting="ELMS2026 GT3 Porsche_911_GT3_R_LMGT3"
//	UpgradeSetting=(1346641,0,0,0)
//	//VEH=C:\…\Le Mans Ultimate\Installed\Vehicles\911GT3R_2024\1.21\75_26_PROT92649671.VEH
//	//BOP=17
//	//Note: settings commented out if using the default
//
//	[GENERAL]
//	FuelSetting=83//0.84
//	FuelCapacitySetting=0//84.0l (33.1 laps)
//	VirtualEnergySetting=100//100% (32.6 laps)
//	[FRONTLEFT]
//	CamberSetting=24//-2.0 °
//
// The number before "//" is the step (click) of the setting, counted from 0; the text after it is what the
// game showed, in the language of whoever saved the file ("18 (morbida)", "Media"). The real value of a step
// can't be worked out from the file (it is in the car's own files), so SetupMan shows the game's text and
// compares the steps. VehicleClassSetting names the championship, class and car in any order
// ("GT3 Porsche_911_GT3_R_LMGT3 WEC2025" in another file). Fuel: litres = FuelSetting's ratio × the virtual
// energy %, as FuelCapacitySetting's text shows.

// header is the section name SetupMan gives the lines before the first [SECTION].
const header = "HEADER"

// Parse reads an LMU setup file.
func Parse(raw []byte) ([]setup.Field, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var fields []setup.Field
	sec := header
	hasClass := false
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64<<10), 8<<20) // a long note on one line must not end the file
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if line[0] == '[' {
			if !strings.HasSuffix(line, "]") {
				continue // not a section line SetupMan knows: skipped, kept in the file as it is
			}
			sec = strings.ToUpper(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		off := strings.HasPrefix(line, "//")
		body := strings.TrimSpace(strings.TrimPrefix(line, "//"))
		key, rest, ok := strings.Cut(body, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " :") {
			// a remark ("//Note: settings commented out if using the default", "//AI Tweaks=17"), or a line a newer
			// LMU writes that SetupMan doesn't know: skipped, never a reason to refuse the setup (code review
			// 2026-12-06). It stays in the file as it is; whether a file is an LMU setup is VehicleClassSetting's job.
			continue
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

func headerValue(fields []setup.Field, key string) string {
	for _, f := range fields {
		if f.Path == header+"."+key {
			return strings.Trim(f.Value, `"`)
		}
	}
	return ""
}

// carID is the car's folder in the //VEH line (e.g. "911GT3R_2024"): the same for every championship the
// car races in. Without that line: the car's part of VehicleClassSetting.
func carID(fields []setup.Field) string {
	if veh := strings.ReplaceAll(headerValue(fields, "VEH"), `\`, "/"); veh != "" {
		parts := strings.Split(veh, "/")
		for i, p := range parts {
			if strings.EqualFold(p, "Vehicles") && i+1 < len(parts)-1 {
				return parts[i+1]
			}
		}
	}
	_, car := classes(headerValue(fields, "VehicleClassSetting"))
	return car
}

// The classes LMU races; a part of VehicleClassSetting like "WEC2025" is the championship.
var (
	knownClasses = map[string]string{"hypercar": "Hypercar", "lmp2": "LMP2", "lmp2_elms": "LMP2", "lmp3": "LMP3",
		"gte": "GTE", "lmgte": "GTE", "gt3": "GT3", "lmgt3": "GT3"}
	championship = regexp.MustCompile(`^[A-Za-z]+[0-9]{4}$`)
)

// classes splits VehicleClassSetting into the class ("GT3", "" if none) and the car ("Porsche_911_GT3_R_LMGT3").
func classes(vcs string) (class, car string) {
	for _, p := range strings.Fields(vcs) {
		switch c, ok := knownClasses[strings.ToLower(p)]; {
		case ok:
			if class == "" {
				class = c
			}
		case championship.MatchString(p):
		case len(p) > len(car):
			car = p
		}
	}
	return class, car
}

var wheels = map[string]struct{ short, col string }{
	"FRONTLEFT":  {"FL", "Left front"},
	"FRONTRIGHT": {"FR", "Right front"},
	"REARLEFT":   {"RL", "Left rear"},
	"REARRIGHT":  {"RR", "Right rear"},
}

// notAdjustable is the game's text for a setting the car doesn't have or can't change. The text is in the
// language of whoever saved the file: "N/D" is Italian; "Non-adjustable" and "Fixed" stay English.
var notAdjustable = map[string]bool{"n/a": true, "n/d": true, "non-adjustable": true, "fixed": true}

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
	switch {
	case sec == header || sec == "BASIC" || key == "Notes" || key == "Symmetric":
		// car, upgrades, the game's simple setup sliders, the notes and the symmetric switch: not part of the setup's values
		f.Excluded, f.Hidden, f.NoEdit = true, true, true
	case off || notAdjustable[strings.ToLower(shown)]:
		f.Excluded, f.Hidden, f.NoEdit = true, true, true
	case key == "FuelCapacitySetting":
		// always step 0; its text is the fuel in litres (ratio × virtual energy), which those two settings already hold
		f.Excluded = true
		f.Hidden = shown == "" // no text: SetupMan changed the fuel and couldn't work the litres out (D-271)
	case shown == "":
		// LMU writes a text after every step; SetupMan leaves it out when it changed a step it knows no text for
		f.Note = "A value without the game's text was changed in SetupMan; it shows as the step number until " +
			"LMU saves the setup again."
	}
	return f
}

// Readable names for the usual settings; anything else gets a name made from its key.
var names = map[string]struct{ label, section string }{
	"FuelSetting":                   {"Fuel ratio", "Strategy"},
	"FuelCapacitySetting":           {"Fuel", "Strategy"},
	"VirtualEnergySetting":          {"Virtual energy", "Strategy"},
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
	"FrontToeOffsetSetting":         {"Toe offset front", "Alignment"},
	"RearToeOffsetSetting":          {"Toe offset rear", "Alignment"},
	"LeftCasterSetting":             {"Caster left", "Alignment"},
	"RightCasterSetting":            {"Caster right", "Alignment"},
	"SteerLockSetting":              {"Steering lock", "Electronics"},
	"RearBrakeSetting":              {"Brake bias", "Mechanical balance"},
	"BrakeMigrationSetting":         {"Brake migration", "Mechanical balance"},
	"BrakePressureSetting":          {"Brake pressure", "Mechanical balance"},
	"TCSetting":                     {"Traction control", "Electronics"},
	"ABSSetting":                    {"ABS system", "Electronics"},
	"TractionControlMapSetting":     {"TC", "Electronics"},
	"TCPowerCutMapSetting":          {"TC power cut", "Electronics"},
	"TCSlipAngleMapSetting":         {"TC slip angle", "Electronics"},
	"AntilockBrakeSystemMapSetting": {"ABS", "Electronics"},
	"RevLimitSetting":               {"Rev limit", "Electronics"},
	"EngineBoostSetting":            {"Engine boost", "Electronics"},
	"RegenerationMapSetting":        {"Regeneration", "Electronics"},
	"ElectricMotorMapSetting":       {"Electric motor map", "Electronics"},
	"EngineMixtureSetting":          {"Engine mixture", "Electronics"},
	"EngineBrakingMapSetting":       {"Engine braking", "Electronics"},
	"FinalDriveSetting":             {"Final drive", "Drivetrain"},
	"RatioSetSetting":               {"Gear ratios", "Drivetrain"},
	"DiffPowerSetting":              {"Differential power", "Drivetrain"},
	"DiffCoastSetting":              {"Differential coast", "Drivetrain"},
	"DiffPreloadSetting":            {"Differential preload", "Drivetrain"},
	"CamberSetting":                 {"Camber", "Alignment"},
	"PressureSetting":               {"Tyre pressure", "Tyres"},
	"CompoundSetting":               {"Tyre compound", "Tyres"},
	"PackerSetting":                 {"Packers", "Mechanical balance"},
	"SpringSetting":                 {"Spring rate", "Mechanical balance"},
	"TenderSpringSetting":           {"Tender spring", "Mechanical balance"},
	"TenderTravelSetting":           {"Tender travel", "Mechanical balance"},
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
