// Package privatelog keeps personal details out of setupman.log, because people attach it to public problem
// reports (D-259): the Windows user name, the computer name, addresses and network folders.
package privatelog

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Writer passes what is written on to w without the personal details. The log package writes whole lines.
func Writer(w io.Writer) io.Writer {
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	return writer{w, newCleaner(home, host)}
}

type writer struct {
	w io.Writer
	c *cleaner
}

func (w writer) Write(p []byte) (int, error) {
	if _, err := io.WriteString(w.w, w.c.clean(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// CleanFile takes the personal details out of a log an older version wrote. A file that can't be changed is left alone.
func CleanFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	s := newCleaner(home, host).clean(string(b))
	if s == string(b) {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, []byte(s), 0o644) == nil && os.Rename(tmp, path) == nil {
		return
	}
	os.Remove(tmp)
}

type rule struct {
	re   *regexp.Regexp
	with string
}

type cleaner struct{ rules []rule }

const sep = `[\\/]+`

func newCleaner(home, host string) *cleaner {
	c := &cleaner{}
	add := func(expr, with string) { c.rules = append(c.rules, rule{regexp.MustCompile(expr), with}) }
	if home != "" && len(filepath.Base(home)) > 1 {
		parts := strings.FieldsFunc(home, func(r rune) bool { return r == '\\' || r == '/' })
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		add(`(?i)\b`+strings.Join(parts, sep)+`\b`, "%USERPROFILE%")
	}
	// another user's folder, e.g. in a path from a restored backup
	add(`(?i)\b([a-z]:`+sep+`Users`+sep+`)[^\\/:*?"<>|\r\n]+`, "${1}[user]")
	// a network folder: the server, and folders that can hold a name
	add(`\\\\[A-Za-z0-9_.$?-][^\r\n:"')]*`, "[network folder]")
	if len(host) >= 4 {
		add(`(?i)\b`+regexp.QuoteMeta(host)+`\b`, "%COMPUTERNAME%")
	}
	c.rules = append(c.rules, rule{reIP, "[address]"})
	return c
}

// addresses on a home network
var reIP = regexp.MustCompile(`\b(?:192\.168|10\.[0-9]{1,3}|172\.(?:1[6-9]|2[0-9]|3[01])|169\.254)\.[0-9]{1,3}\.[0-9]{1,3}\b`)

func (c *cleaner) clean(s string) string {
	for _, r := range c.rules {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return s
}
