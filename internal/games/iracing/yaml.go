package iracing

import "strings"

// iRacing describes the session (track, cars, the car's setup) in a YAML text, in its live data and in
// every .ibt file. Go has no YAML reader, and the text uses a small part of YAML only: maps, lists of maps
// ("- Key: value" at the same indent as their parent key) and plain one-line values. This reads exactly that.
// iRacing doesn't escape user names (a ':' or '#' can appear in them), so a value is everything after the
// first ": " on its line.

// Pair is one key of a Map with its value: a string, a Map or a List.
type Pair struct {
	Key string
	Val any
}

// Map keeps the keys in the file's order (the setup's sections and settings are shown in that order).
type Map []Pair

// List is a YAML list of maps.
type List []Map

// Get returns the value of a key (nil = not there).
func (m Map) Get(key string) any {
	for _, p := range m {
		if p.Key == key {
			return p.Val
		}
	}
	return nil
}

// Str returns a key's text ("" when missing or not a text).
func (m Map) Str(key string) string {
	s, _ := m.Get(key).(string)
	return s
}

// Map returns a key's map (nil when missing).
func (m Map) Map(key string) Map {
	v, _ := m.Get(key).(Map)
	return v
}

// List returns a key's list (nil when missing).
func (m Map) List(key string) List {
	v, _ := m.Get(key).(List)
	return v
}

// Path follows keys through nested maps: m.Path("WeekendInfo", "TrackName").
func (m Map) Path(keys ...string) any {
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(Map)
		if !ok {
			return nil
		}
		cur = mm.Get(k)
	}
	return cur
}

// PathStr is Path for a text.
func (m Map) PathStr(keys ...string) string {
	s, _ := m.Path(keys...).(string)
	return s
}

type yline struct {
	indent int
	dash   bool
	key    string
	val    string
	hasVal bool
}

// ParseYAML reads iRacing's session text. Lines it doesn't understand are skipped.
func ParseYAML(text string) Map {
	var lines []yline
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		s := strings.TrimRight(raw, " \t\x00")
		trimmed := strings.TrimLeft(s, " ")
		if trimmed == "" || trimmed == "---" || trimmed == "..." || strings.HasPrefix(trimmed, "#") {
			continue
		}
		l := yline{indent: len(s) - len(trimmed)}
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			l.dash = true
			rest := strings.TrimLeft(strings.TrimPrefix(trimmed, "-"), " ")
			l.indent += len(trimmed) - len(rest) // the item's keys line up with the text after "- "
			trimmed = rest
			if trimmed == "" {
				continue
			}
		}
		k, v, ok := strings.Cut(trimmed, ": ")
		switch {
		case ok:
			l.key, l.val, l.hasVal = k, unquote(strings.TrimSpace(v)), true
		case strings.HasSuffix(trimmed, ":"):
			l.key = strings.TrimSuffix(trimmed, ":")
		default:
			continue // a line without a key (a wrapped value): not used
		}
		lines = append(lines, l)
	}
	p := yparser{lines: lines}
	m := p.mapAt(0)
	for p.i < len(p.lines) { // anything at another indent after the first block (shouldn't happen)
		start := p.i
		m = append(m, p.mapAt(p.indent())...)
		if p.i == start {
			p.i++ // a line that can't be read: skipped
		}
	}
	return m
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

type yparser struct {
	lines []yline
	i     int
}

func (p *yparser) indent() int {
	if p.i < len(p.lines) {
		return p.lines[p.i].indent
	}
	return -1
}

// mapAt reads the keys at this indent (a list item's first key carries the dash).
func (p *yparser) mapAt(indent int) Map {
	var m Map
	first := true
	for p.i < len(p.lines) {
		l := p.lines[p.i]
		if l.indent != indent || (l.dash && !first) {
			break
		}
		first = false
		p.i++
		if l.hasVal {
			m = append(m, Pair{l.key, l.val})
			continue
		}
		// children: deeper keys, or a list whose dashes are at this key's indent or deeper
		if p.i < len(p.lines) {
			n := p.lines[p.i]
			switch {
			case n.dash && n.indent > indent:
				m = append(m, Pair{l.key, p.listAt(n.indent)})
				continue
			case n.indent > indent:
				m = append(m, Pair{l.key, p.mapAt(n.indent)})
				continue
			}
		}
		m = append(m, Pair{l.key, ""})
	}
	return m
}

// listAt reads list items whose keys are at this indent.
func (p *yparser) listAt(indent int) List {
	var out List
	for p.i < len(p.lines) && p.lines[p.i].dash && p.lines[p.i].indent == indent {
		out = append(out, p.mapAt(indent))
	}
	return out
}
