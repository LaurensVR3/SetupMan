package ace

import (
	"errors"
	"log"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"setupman/internal/games/gamekit"
)

// TelemetryFolder is where AC EVO writes its MoTeC files; SetupMan only reads it. "" when not found.
func (g *Game) TelemetryFolder() string {
	if sg := gamekit.SavedGames(); sg != "" {
		if f := filepath.Join(sg, "ACE", "MoTec"); gamekit.IsDir(f) {
			return f
		}
	}
	return ""
}

// AC EVO: <car>/<track><layout>/<car>_preset_…_<track><layout>_<Fri May 15 192509 2026>.ld
var reTele = regexp.MustCompile(`(?i)_([a-z]{3} [a-z]{3} +\d{1,2} \d{6} \d{4})\.ld$`)

// ParseTelemetryName reads car, track and time from a MoTeC file's path in AC EVO's folder. The car is the
// folder's name, as in the setups folder; the track keeps its layout ("Road AtlantaGP"), because laps
// of two layouts can't be compared.
func (g *Game) ParseTelemetryName(rel string) (track, car string, saved time.Time, ok bool) {
	parts := strings.Split(rel, "/")
	m := reTele.FindStringSubmatch(path.Base(rel))
	var t time.Time
	err := errors.New("no time in the name")
	if m != nil {
		t, err = time.ParseInLocation("Mon Jan _2 150405 2006", m[1], standardTime())
	}
	if len(parts) != 3 || err != nil {
		// A newer AC EVO may name or file its MoTeC files differently: said once in the log, so a change is
		// noticed instead of sessions silently going missing (code review 2026-12-06, D-279).
		if strings.EqualFold(path.Ext(rel), ".ld") && g.teleWarned.CompareAndSwap(false, true) {
			log.Printf("game AC EVO: MoTeC file %q is not named as SetupMan knows (<car>/<track>/…_<date>.ld): such files are skipped", rel)
		}
		return
	}
	return strings.ToLower(parts[1]), parts[0], t.In(time.Local), true
}

// standardTime is this PC's time without daylight saving: AC EVO names its files in it (checked against
// the file dates on the rig: equal in November, an hour behind in April).
func standardTime() *time.Location {
	y := time.Now().Year()
	_, jan := time.Date(y, 1, 1, 12, 0, 0, 0, time.Local).Zone()
	_, jul := time.Date(y, 7, 1, 12, 0, 0, 0, time.Local).Zone()
	return time.FixedZone("standard", min(jan, jul))
}

// CarInfo and TrackName give readable names for telemetry of cars and tracks without setups.
func (g *Game) CarInfo(id string) (name, brand, class string) {
	c := carInfo(id)
	return c.Name, c.Brand, c.Class
}

// TrackName makes a readable name of a telemetry track id ("road atlantagp" is "Road Atlanta GP").
func (g *Game) TrackName(id string) string {
	for _, l := range layouts {
		if s := strings.TrimSuffix(id, l); s != id && s != "" && !strings.HasSuffix(s, " ") {
			return title(s) + " " + title(l)
		}
	}
	return title(id)
}

// Layout names seen in AC EVO's folders, the longest first.
var layouts = []string{"layout 1a-v2", "touristenfahrten", "gp inner loop", "gp strecke", "international", "national", "gp short", "fosters", "indy", "24h", "gp"}

func title(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		switch w {
		case "gp", "1a-v2":
			words[i] = strings.ToUpper(w)
		case "de":
		default:
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
