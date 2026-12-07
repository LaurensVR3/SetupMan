package iracing

// iRacing's setup files (.sto) are encrypted by iRacing; SetupMan doesn't break that (D-281). What a setup holds
// comes from iRacing itself, in three places, all in the game's own words and units:
//   - the web page iRacing's garage exports next to the setup (<name>.htm, button "Export");
//   - the session text of the live data (DriverSetupName + CarSetup) while the setup is loaded and unchanged;
//   - the session text in iRacing's telemetry files (.ibt) of sessions driven with it.
// The values are kept per exact file content (its SHA-256) in learned-iracing.json, so every version of a setup
// keeps its own values. Only the notes of a .sto are plain text (after the encrypted part); they are read directly.

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"setupman/internal/setup"
)

// entry is one setting as iRacing shows it: section, group (the box within it), label and value text.
type entry [4]string

// stored is what SetupMan learned about one setup file content.
type stored struct {
	Car    string    `json:"car,omitempty"`
	Track  string    `json:"track,omitempty"`  // the track it was driven or exported on (iRacing's own name)
	Source string    `json:"source"`           // "export" (the garage's web page), "session" (live data), "telemetry"
	Seen   time.Time `json:"seen"`             // when it was learned
	Values []entry   `json:"values,omitempty"` // in iRacing's order
}

// contentKey identifies one setup file content.
func contentKey(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// stoNotes reads the notes of a .sto file: the header holds the version (3), the total length, the length of the
// encrypted part and the length of the notes, which follow the encrypted part as UTF-16 text. "" = none.
func stoNotes(b []byte) string {
	if len(b) < 48 || binary.LittleEndian.Uint32(b) != 3 {
		return ""
	}
	body, notes := int(binary.LittleEndian.Uint32(b[8:])), int(binary.LittleEndian.Uint32(b[12:]))
	if body <= 0 || notes <= 0 || notes%2 != 0 || 48+body+notes > len(b) {
		return ""
	}
	raw := b[48+body : 48+body+notes]
	u := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		c := binary.LittleEndian.Uint16(raw[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return strings.TrimSpace(string(utf16.Decode(u)))
}

// isSto reports whether b looks like an iRacing setup file (a small header with consistent lengths).
func isSto(b []byte) bool {
	if len(b) < 16 {
		return false
	}
	v := binary.LittleEndian.Uint32(b)
	return v >= 1 && v <= 16
}

// fromCarSetup turns the CarSetup part of iRacing's session text into entries.
func fromCarSetup(m Map) []entry {
	var out []entry
	var walk func(path []string, m Map)
	walk = func(path []string, m Map) {
		for _, p := range m {
			switch v := p.Val.(type) {
			case string:
				if len(path) == 0 && p.Key == "UpdateCount" {
					continue
				}
				e := entry{"", "", camelWords(p.Key), v}
				if len(path) > 0 {
					e[0] = sectionName(path[0])
				}
				if len(path) > 1 {
					e[1] = camelWords(strings.Join(path[1:], " "))
				}
				out = append(out, e)
			case Map:
				walk(append(append([]string{}, path...), p.Key), v)
			}
		}
	}
	walk(nil, m)
	return out
}

// sectionName names the top parts of iRacing's setups as its garage tabs do.
func sectionName(key string) string {
	switch key {
	case "TiresAero":
		return "Tires & aero"
	case "DriveBrake":
		return "Drivetrain & brakes"
	case "InCarDials":
		return "In-car dials"
	}
	return camelWords(key)
}

// camelWords: "LeftFrontTire" → "Left front tire", "LastTempsOMI" → "Last temps OMI", "ArbBlades" → "Arb blades".
func camelWords(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1]) ||
			(i+1 < len(rs) && unicode.IsLower(rs[i+1]) && unicode.IsUpper(rs[i-1]))) {
			b.WriteRune(' ')
		}
		b.WriteRune(r)
	}
	ws := strings.Fields(b.String())
	for i, w := range ws {
		if i > 0 && len(w) > 1 && strings.ToUpper(w) != w {
			ws[i] = strings.ToLower(w)
		}
	}
	return strings.Join(ws, " ")
}

var (
	reH2   = regexp.MustCompile(`(?is)<h2>\s*<u>(.*?)</u>\s*</h2>`)
	reTag  = regexp.MustCompile(`(?s)<[^>]*>`)
	reHead = regexp.MustCompile(`(?is)<h2[^>]*>\s*iRacing\.com Motorsport Simulations\s*<br>\s*(.*?)\s+setup:\s*(.*?)<br>\s*track:\s*(.*?)</h2>`)
	reItem = regexp.MustCompile(`(?is)([^<>]+?):\s*((?:<u>[^<]*</u>(?:\s*<br>)?\s*(?:of\s*)?)+)`)
	reU    = regexp.MustCompile(`(?is)<u>([^<]*)</u>`)
)

// fromExport reads the web page iRacing's garage exports: the car, the track and every setting.
func fromExport(page []byte) (car, track string, out []entry) {
	text := string(page)
	if !strings.Contains(text, "iRacing.com") {
		return "", "", nil
	}
	if m := reHead.FindStringSubmatch(text); m != nil {
		car, track = strings.TrimSpace(html.UnescapeString(m[1])), strings.TrimSpace(html.UnescapeString(m[3]))
	}
	heads := reH2.FindAllStringSubmatchIndex(text, -1)
	for i, h := range heads {
		title := strings.TrimSuffix(strings.TrimSpace(html.UnescapeString(text[h[2]:h[3]])), ":")
		if strings.EqualFold(title, "notes") || len(title) > 40 {
			continue // the notes, and lines of the car's description written as headings
		}
		end := len(text)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		body := strings.ReplaceAll(text[h[1]:end], "\n", " ")
		for _, it := range reItem.FindAllStringSubmatch(body, -1) {
			label := strings.TrimSpace(html.UnescapeString(reTag.ReplaceAllString(it[1], "")))
			label = strings.TrimSpace(label[strings.LastIndex(label, ">")+1:])
			var vals []string
			for _, u := range reU.FindAllStringSubmatch(it[2], -1) {
				vals = append(vals, strings.TrimSpace(html.UnescapeString(u[1])))
			}
			if label == "" || len(vals) == 0 {
				continue
			}
			sep := ", "
			if strings.Contains(it[2], "of") && len(vals) == 2 {
				sep = " of " // "Third spring defl: 0.538 in of 3.753 in"
			}
			out = append(out, entry{titleCase(title), "", label, strings.Join(vals, sep)})
		}
	}
	return car, track, out
}

func titleCase(s string) string {
	s = strings.ToLower(s)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// wheels: the words for each corner, as iRacing writes them; Col names it as SetupMan's setup page does.
var wheels = []struct{ words, col string }{
	{"left front", "Left front"}, {"right front", "Right front"}, {"left rear", "Left rear"}, {"right rear", "Right rear"},
}

// splitWheel takes the corner out of a section or group name ("Left front tire" → "Tire", "Left front").
func splitWheel(s string) (rest, col string) {
	low := strings.ToLower(s)
	for _, w := range wheels {
		if i := strings.Index(low, w.words); i >= 0 {
			rest = strings.TrimSpace(s[:i] + s[i+len(w.words):])
			return titleCase(rest), w.col
		}
	}
	return s, ""
}

// key reduces a name to its letters and digits, without the word tire: the same setting has the same key in
// the session text ("LeftFrontTire", "StartingPressure") and in the exported page ("LEFT FRONT TIRE",
// "Starting pressure").
func key(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("tires", "", "tire", "", "tyres", "", "tyre", "").Replace(s)
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// measured: values the garage shows that are results, not settings (they change by driving, or follow from the
// settings): shown, not counted in the similarity score.
func measured(label, group string) bool {
	l := strings.ToLower(label)
	for _, p := range []string{"last ", "tread remaining", "corner weight", "at speed", "aero balance", "downforce to drag",
		"defl", "speed in ", "front downforce", "total brake bias"} {
		if strings.HasPrefix(l, p) || strings.Contains(l, p) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(group), "calc")
}

var reNum = regexp.MustCompile(`^\s*([+-]?\d+(?:\.\d+)?)\s*(.*)$`)

// fieldsOf turns learned entries (and the notes) into SetupMan's fields. Every value is shown as iRacing shows
// it; none can be changed by SetupMan.
func fieldsOf(es []entry, notes string) []setup.Field {
	var out []setup.Field
	seen := map[string]int{}
	for _, e := range es {
		section, group, label, val := e[0], e[1], e[2], e[3]
		grp, col := splitWheel(group)
		if col == "" {
			var sec string
			if sec, col = splitWheel(section); col != "" {
				section, grp = "Tires & aero", sec // the exported page names corners as its sections
				if !strings.Contains(strings.ToLower(e[0]), "tire") {
					section = "Chassis"
				}
			}
		}
		p := key(group)
		if p == "" {
			p = key(e[0])
		}
		p += "." + key(label)
		seen[p]++
		if n := seen[p]; n > 1 {
			p += "#" + strconv.Itoa(n)
		}
		row := label
		if l := strings.ToLower(label); strings.HasPrefix(l, "last temps ") {
			row = "Last temps" // "O M I" on the left wheels, "I M O" on the right: always left to right as seen from behind
		}
		f := setup.Field{Path: p, Label: label, Section: section, Group: grp, Col: col, Row: row, Value: val,
			Kind: "string", NoEdit: true, Excluded: measured(label, group)}
		if f.Section == "" {
			f.Section = "Setup"
		}
		if m := reNum.FindStringSubmatch(val); m != nil && !strings.Contains(m[2], ",") && !strings.Contains(m[2], ":") {
			if n, err := strconv.ParseFloat(m[1], 64); err == nil && len(strings.TrimSpace(m[2])) <= 16 && !strings.ContainsAny(m[2], "0123456789") {
				// the number alone, its unit apart (as the other games), so it is shown and compared as a number
				f.Num, f.Kind, f.Value, f.Real = n, "float", strings.TrimPrefix(m[1], "+"), true
				if !strings.Contains(m[1], ".") {
					f.Kind = "int"
				}
				f.Unit = strings.TrimSpace(m[2])
			}
		}
		out = append(out, f)
	}
	sortWheels(out)
	if notes != "" {
		out = append(out, setup.Field{Path: "notes", Label: "Notes", Section: "Notes", Value: notes, Kind: "string", NoEdit: true, Excluded: true})
	}
	return out
}

// wheelRank orders the corners as the other games show them: left front, right front, left rear, right rear.
var wheelRank = map[string]int{"Left front": 0, "Right front": 1, "Left rear": 2, "Right rear": 3}

// sortWheels puts each run of corner values of one section in SetupMan's corner order (iRacing lists the left
// side first), keeping the order of the rows.
func sortWheels(fs []setup.Field) {
	for i := 0; i < len(fs); {
		j := i
		for j < len(fs) && fs[j].Col != "" && fs[j].Section == fs[i].Section {
			j++
		}
		if j > i+1 {
			sort.SliceStable(fs[i:j], func(a, b int) bool { return wheelRank[fs[i+a].Col] < wheelRank[fs[i+b].Col] })
		}
		if j == i {
			j++
		}
		i = j
	}
}
