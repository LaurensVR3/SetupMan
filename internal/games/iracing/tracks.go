package iracing

import (
	"strings"

	"setupman/internal/games/gamekit"
)

// iRacing keeps setups per car only; drivers and setup shops sort them into folders named after the track
// (often with a season folder around them: "26S1\Spa"), or put the track in the file name. SetupMan reads the
// track from those names (D-281). The ids are the base names of iRacing's own track folders, the aliases the
// short names drivers use. A setup whose names hold no track is listed under "Any track".

type trackInfo struct {
	id, name string
	aliases  []string // lower case; several words allowed ("road atlanta"); written without spaces too
}

var trackTable = []trackInfo{
	{"spa", "Spa-Francorchamps", []string{"spa", "francorchamps", "spa24", "spa24h"}},
	{"monza", "Monza", []string{"monza"}},
	{"nurburgring", "Nürburgring", []string{"nurburgring", "nürburgring", "nordschleife", "nring", "nurb", "ring24"}},
	{"silverstone", "Silverstone", []string{"silverstone"}},
	{"brandshatch", "Brands Hatch", []string{"brands hatch", "brands"}},
	{"donington", "Donington Park", []string{"donington"}},
	{"oulton", "Oulton Park", []string{"oulton"}},
	{"snetterton", "Snetterton", []string{"snetterton"}},
	{"knockhill", "Knockhill", []string{"knockhill"}},
	{"thruxton", "Thruxton", []string{"thruxton"}},
	{"cadwell", "Cadwell Park", []string{"cadwell"}},
	{"croft", "Croft", []string{"croft"}},
	{"zandvoort", "Zandvoort", []string{"zandvoort"}},
	{"zolder", "Zolder", []string{"zolder"}},
	{"redbullring", "Red Bull Ring", []string{"red bull ring", "redbull", "spielberg", "rbr", "osterreichring"}},
	{"hockenheim", "Hockenheim", []string{"hockenheim", "hockenheimring"}},
	{"sachsenring", "Sachsenring", []string{"sachsenring"}},
	{"oschersleben", "Oschersleben", []string{"oschersleben"}},
	{"imola", "Imola", []string{"imola"}},
	{"mugello", "Mugello", []string{"mugello"}},
	{"misano", "Misano", []string{"misano"}},
	{"barcelona", "Barcelona-Catalunya", []string{"barcelona", "catalunya", "montmelo"}},
	{"navarra", "Navarra", []string{"navarra"}},
	{"jerez", "Jerez", []string{"jerez"}},
	{"ricardotormo", "Valencia (Ricardo Tormo)", []string{"ricardo tormo", "valencia"}},
	{"motorland", "MotorLand Aragón", []string{"motorland", "aragon"}},
	{"algarve", "Portimão (Algarve)", []string{"algarve", "portimao", "portimão"}},
	{"lemans", "Le Mans", []string{"le mans", "lemans", "sarthe"}},
	{"paulricard", "Paul Ricard", []string{"paul ricard", "ricard", "castellet"}},
	{"magnycours", "Magny-Cours", []string{"magny cours", "magny"}},
	{"ledenon", "Lédenon", []string{"ledenon"}},
	{"hungaroring", "Hungaroring", []string{"hungaroring", "budapest"}},
	{"rudskogen", "Rudskogen", []string{"rudskogen"}},
	{"suzuka", "Suzuka", []string{"suzuka"}},
	{"fuji", "Fuji", []string{"fuji"}},
	{"okayama", "Okayama", []string{"okayama"}},
	{"twinring", "Motegi", []string{"motegi", "twin ring", "twinring"}},
	{"tsukuba", "Tsukuba", []string{"tsukuba"}},
	{"mountpanorama", "Mount Panorama (Bathurst)", []string{"mount panorama", "bathurst", "panorama"}},
	{"phillipisland", "Phillip Island", []string{"phillip island", "phillip"}},
	{"sandown", "Sandown", []string{"sandown"}},
	{"thebend", "The Bend", []string{"the bend", "thebend"}},
	{"winton", "Winton", []string{"winton"}},
	{"oranpark", "Oran Park", []string{"oran park"}},
	{"adelaide", "Adelaide", []string{"adelaide"}},
	{"interlagos", "Interlagos", []string{"interlagos"}},
	{"mexicocity", "Mexico City", []string{"mexico city", "mexico", "hermanos rodriguez"}},
	{"cota", "Circuit of the Americas", []string{"cota", "americas", "austin"}},
	{"daytona", "Daytona", []string{"daytona", "roar"}},
	{"sebring", "Sebring", []string{"sebring"}},
	{"roadatlanta", "Road Atlanta", []string{"road atlanta", "ratl"}},
	{"lagunaseca", "Laguna Seca", []string{"laguna seca", "laguna", "weathertech"}},
	{"watkins", "Watkins Glen", []string{"watkins glen", "watkins", "glen", "wgi"}},
	{"roadamerica", "Road America", []string{"road america", "elkhart"}},
	{"midohio", "Mid-Ohio", []string{"mid ohio", "midohio"}},
	{"limerock", "Lime Rock", []string{"lime rock", "limerock"}},
	{"vir", "Virginia International Raceway", []string{"vir", "virginia"}},
	{"sonoma", "Sonoma", []string{"sonoma", "sears point", "infineon"}},
	{"summit", "Summit Point", []string{"summit point", "summit"}},
	{"longbeach", "Long Beach", []string{"long beach"}},
	{"detroit", "Detroit", []string{"detroit", "belle isle"}},
	{"barber", "Barber", []string{"barber"}},
	{"mosport", "Canadian Tire Motorsport Park", []string{"mosport", "ctmp", "bowmanville", "canadian tire"}},
	{"montreal", "Montréal (Gilles Villeneuve)", []string{"montreal", "villeneuve"}},
	{"monttremblant", "Mont-Tremblant", []string{"mont tremblant", "tremblant"}},
	{"portland", "Portland", []string{"portland"}},
	{"stpete", "St. Petersburg", []string{"st pete", "stpete", "st petersburg"}},
	{"toronto", "Toronto", []string{"toronto"}},
	{"chicagostreet", "Chicago Street Course", []string{"chicago street", "chicagostreet"}},
	{"coronado", "Coronado", []string{"coronado"}},
	{"miami", "Miami", []string{"miami"}},
	{"newjersey", "New Jersey Motorsports Park", []string{"njmp", "new jersey", "thunderbolt"}},
	{"willowsprings", "Willow Springs", []string{"willow springs", "willow"}},
	{"firebird", "Firebird", []string{"firebird"}},
	{"charlotte", "Charlotte", []string{"charlotte", "roval"}},
	{"indianapolis", "Indianapolis", []string{"indianapolis", "indy"}},
	{"talladega", "Talladega", []string{"talladega"}},
	{"bristol", "Bristol", []string{"bristol"}},
	{"martinsville", "Martinsville", []string{"martinsville"}},
	{"phoenix", "Phoenix", []string{"phoenix"}},
	{"texas", "Texas", []string{"texas"}},
	{"lasvegas", "Las Vegas", []string{"las vegas", "vegas"}},
	{"kansas", "Kansas", []string{"kansas"}},
	{"michigan", "Michigan", []string{"michigan"}},
	{"pocono", "Pocono", []string{"pocono"}},
	{"dover", "Dover", []string{"dover"}},
	{"darlington", "Darlington", []string{"darlington"}},
	{"richmond", "Richmond", []string{"richmond"}},
	{"homestead", "Homestead-Miami", []string{"homestead"}},
	{"atlanta", "Atlanta", []string{"atlanta"}},
	{"iowa", "Iowa", []string{"iowa"}},
	{"nashville", "Nashville", []string{"nashville"}},
	{"newhampshire", "New Hampshire", []string{"new hampshire", "loudon"}},
	{"autoclub", "Auto Club", []string{"auto club", "fontana"}},
	{"chicagoland", "Chicagoland", []string{"chicagoland"}},
	{"kentucky", "Kentucky", []string{"kentucky"}},
	{"northwilkesboro", "North Wilkesboro", []string{"north wilkesboro", "wilkesboro"}},
	{"eldora", "Eldora", []string{"eldora"}},
	{"knoxville", "Knoxville", []string{"knoxville"}},
	{"williamsgrove", "Williams Grove", []string{"williams grove"}},
}

var trackByID = func() map[string]*trackInfo {
	m := map[string]*trackInfo{}
	for i := range trackTable {
		m[trackTable[i].id] = &trackTable[i]
	}
	return m
}()

// words splits a name into lower-case words of letters and digits ("26S1_Spa-GP race" → 26s1 spa gp race).
// accents: letters with accents written without them ("Lédenon" = "ledenon").
var accents = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "ç", "c", "é", "e", "è", "e",
	"ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i", "ñ", "n", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ß", "ss")

func words(s string) []string {
	return strings.FieldsFunc(accents.Replace(strings.ToLower(s)), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0xC0)
	})
}

// findTrack looks for a known track in a name: a whole alias (one or more words), or an alias of at least 5
// letters at the start of a word ("spagp", "monza2024"). "" = none.
func findTrack(name string) string {
	ws := words(name)
	if len(ws) == 0 {
		return ""
	}
	joined := " " + strings.Join(ws, " ") + " "
	best, bestLen := "", 0
	for _, t := range trackTable {
		for _, a := range t.aliases {
			aw := strings.Join(words(a), " ")
			n := len(aw)
			if n <= bestLen {
				continue
			}
			if strings.Contains(joined, " "+aw+" ") {
				best, bestLen = t.id, n
				continue
			}
			flat := strings.ReplaceAll(aw, " ", "")
			if len(flat) >= 5 {
				for _, w := range ws {
					if strings.HasPrefix(w, flat) {
						best, bestLen = t.id, n
						break
					}
				}
			}
		}
	}
	return best
}

// trackOfSetup gives the track of a setup from its folders inside the car folder (the nearest folder first)
// and its file name.
func trackOfSetup(sub, file string) (id, name string) {
	parts := strings.Split(sub, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if id := findTrack(parts[i]); id != "" {
			return id, trackByID[id].name
		}
	}
	if id := findTrack(file); id != "" {
		return id, trackByID[id].name
	}
	return "any", "Any track"
}

// tableTrackName names a track id of the table ("" = not in it).
func tableTrackName(id string) string {
	if t := trackByID[strings.ToLower(id)]; t != nil {
		return t.name
	}
	return ""
}

// wordsName makes a readable name from an iRacing id ("spielberg gp" → "Spielberg Gp").
func wordsName(id string) string { return gamekit.Words(strings.ReplaceAll(id, " ", "_")) }

// SetupTrack: the setups' track for a session's track, as iRacing's session text names it ("spa up" → "spa").
func (g *Game) SetupTrack(sessionTrack string) string { return findTrack(sessionTrack) }
