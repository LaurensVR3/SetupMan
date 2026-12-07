package iracing

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"setupman/internal/games/gamekit"
)

// fakeSto builds a file with the .sto header: version 3, lengths, a 32-byte key area, an "encrypted" part and notes.
func fakeSto(body []byte, notes string) []byte {
	n := utf16.Encode([]rune(notes + "\x00"))
	nb := make([]byte, 2*len(n))
	for i, c := range n {
		binary.LittleEndian.PutUint16(nb[2*i:], c)
	}
	h := make([]byte, 48)
	binary.LittleEndian.PutUint32(h[0:], 3)
	binary.LittleEndian.PutUint32(h[4:], uint32(40+len(body)+len(nb)))
	binary.LittleEndian.PutUint32(h[8:], uint32(len(body)))
	binary.LittleEndian.PutUint32(h[12:], uint32(len(nb)))
	return append(append(append(h, body...), nb...), make([]byte, 8)...)
}

func TestStoNotes(t *testing.T) {
	b := fakeSto(make([]byte, 64), "Spa race, 26 °C")
	if got := stoNotes(b); got != "Spa race, 26 °C" {
		t.Fatalf("notes %q", got)
	}
	if !isSto(b) || isSto([]byte("{}")) {
		t.Fatal("isSto")
	}
}

func TestTrackOfSetup(t *testing.T) {
	cases := []struct{ sub, file, want string }{
		{"Spa", "race", "spa"},
		{"26S1/Watkins Glen", "quali", "watkins"},
		{"", "ARA_23S1_W13_RBR_R_2", "redbullring"},
		{"", "baseline", "any"},
		{"Season 3", "road atlanta race", "roadatlanta"},
		{"", "monza2024_q", "monza"},
		{"", "atlanta oval", "atlanta"},
	}
	for _, c := range cases {
		if id, _ := trackOfSetup(c.sub, c.file); id != c.want {
			t.Errorf("%q %q: %q, want %q", c.sub, c.file, id, c.want)
		}
	}
}

const sessionSample = `---
WeekendInfo:
 TrackName: spielberg gp
 TrackDisplayName: Red Bull Ring
 TrackConfigName: Grand Prix
 TrackCountry: Austria
 TrackLatitude: 47.220305 m
 TrackLongitude: 14.766722 m
SessionInfo:
 Sessions:
 - SessionNum: 0
   SessionType: Offline Testing
DriverInfo:
 DriverCarIdx: 0
 DriverCarFuelMaxLtr: 120.000
 DriverCarMaxFuelPct: 0.500
 DriverSetupName: race.sto
 DriverSetupIsModified: 0
 DriverSetupLoadTypeName: user
 Drivers:
 - CarIdx: 0
   CarPath: porsche992rgt3
   CarScreenName: Porsche 911 GT3 R (992)
   CarClassShortName: GT3
CarSetup:
 UpdateCount: 11
 TiresAero:
  LeftFrontTire:
   StartingPressure: 165.5 kPa
   LastHotPressure: 24.1 psi
   LastTempsOMI: 89C, 96C, 101C
  AeroPackage:
   RearWingGurney: 0 mm
 Chassis:
  LeftFront:
   Camber: -3.15 deg
 DriveBrake:
  BrakeSystemConfig:
   BaseBrakeBias: 52.5% (BBAL)
`

func TestFieldsFromSession(t *testing.T) {
	fs := fieldsOf(fromCarSetup(ParseYAML(sessionSample).Map("CarSetup")), "my notes")
	by := map[string]int{}
	for i, f := range fs {
		by[f.Path] = i
	}
	sp, ok := by["leftfront.startingpressure"]
	if !ok {
		t.Fatalf("paths %v", by)
	}
	f := fs[sp]
	if f.Num != 165.5 || f.Unit != "kPa" || f.Col != "Left front" || f.Section != "Tires & aero" || f.Excluded || !f.NoEdit {
		t.Fatalf("pressure %+v", f)
	}
	if f := fs[by["leftfront.lasthotpressure"]]; !f.Excluded {
		t.Fatalf("hot pressure counted %+v", f)
	}
	if f := fs[by["leftfront.lasttempsomi"]]; f.Kind != "string" {
		t.Fatalf("temps %+v", f)
	}
	if f := fs[by["leftfront.camber"]]; f.Num != -3.15 || f.Section != "Chassis" {
		t.Fatalf("camber %+v", f)
	}
	if f := fs[by["brakesystemconfig.basebrakebias"]]; f.Num != 52.5 {
		t.Fatalf("bias %+v", f)
	}
	if f := fs[by["notes"]]; f.Value != "my notes" || !f.Excluded {
		t.Fatalf("notes %+v", f)
	}
}

const exportSample = `<html><head><title>iRacing.com Motorsport Simulations Car Setup</title></head><body>
<H2 align="center">iRacing.com Motorsport Simulations<br>
porsche992rgt3 setup: &lt;race&gt;<br>
track: spielberg gp</H2><br>
<H2><U>LEFT FRONT TIRE:</U></H2>
Starting pressure: <U>165.5 kPa</U><br>Last temps O M I: <U>89C</U><br><U>96C</U><br><U>101C</U><br><br>
<H2><U>LEFT FRONT:</U></H2>
Camber: <U>-3.15 deg</U><br><br>
<H2><U>REAR:</U></H2>
Third spring defl: <U>0.538 in</U><br>of <U>3.753 in</U><br>Cross weight: <U>50.0%</U><br><br>
<H2><U>NOTES:</U></H2>
some text
</body></html>`

func TestFromExport(t *testing.T) {
	car, track, es := fromExport([]byte(exportSample))
	if car != "porsche992rgt3" || track != "spielberg gp" {
		t.Fatalf("car %q track %q", car, track)
	}
	fs := fieldsOf(es, "")
	by := map[string]string{}
	for _, f := range fs {
		by[f.Path] = f.Value
	}
	// the same keys as the session text's
	if by["leftfront.startingpressure"] != "165.5 kPa" || by["leftfront.camber"] != "-3.15 deg" || by["leftfront.lasttempsomi"] != "89C, 96C, 101C" {
		t.Fatalf("fields %v", by)
	}
	if by["rear.thirdspringdefl"] != "0.538 in of 3.753 in" || by["rear.crossweight"] != "50.0%" {
		t.Fatalf("rear %v", by)
	}
}

// fakeBlock builds an irsdk block: header, variables, the session text and one row.
func fakeBlock(t *testing.T, vals map[string]float64, session string) []byte {
	t.Helper()
	type vd struct {
		name string
		typ  int
	}
	var vars []vd
	for _, n := range []string{"SessionTime", "SessionNum", "IsOnTrack", "IsReplayPlaying", "LapCompleted", "LapLastLapTime",
		"LapCurrentLapTime", "PlayerCarInPitStall", "OnPitRoad", "PlayerCarMyIncidentCount", "PlayerTrackSurface", "FuelLevel",
		"AirTemp", "TrackTempCrew", "dcBrakeBias", "SessionTimeRemain", "SessionLapsTotal", "LapDistPct", "Speed", "PitSvFuel",
		"PitSvLFP", "PitSvRFP", "PitSvLRP", "PitSvRRP", "dcTractionControl"} {
		typ := typeFloat
		switch n {
		case "SessionTime", "SessionTimeRemain":
			typ = typeDouble
		case "SessionNum", "LapCompleted", "PlayerCarMyIncidentCount", "PlayerTrackSurface", "SessionLapsTotal":
			typ = typeInt
		case "IsOnTrack", "IsReplayPlaying", "PlayerCarInPitStall", "OnPitRoad":
			typ = typeBool
		}
		vars = append(vars, vd{n, typ})
	}
	rowLen, offs := 0, map[string]int{}
	for _, v := range vars {
		offs[v.name] = rowLen
		rowLen += typeSize[v.typ]
	}
	varAt := headerSize
	sessAt := varAt + len(vars)*varHeaderSize
	rowAt := sessAt + len(session) + 1
	b := make([]byte, rowAt+rowLen)
	put := func(o, v int) { binary.LittleEndian.PutUint32(b[o:], uint32(int32(v))) }
	put(0, 2)
	put(4, statusConnected)
	put(8, 60)
	put(12, 1)
	put(16, len(session))
	put(20, sessAt)
	put(24, len(vars))
	put(28, varAt)
	put(32, 1)
	put(36, rowLen)
	put(48, 100) // tick
	put(52, rowAt)
	for i, v := range vars {
		o := varAt + i*varHeaderSize
		put(o, v.typ)
		put(o+4, offs[v.name])
		put(o+8, 1)
		copy(b[o+16:], v.name)
	}
	copy(b[sessAt:], session)
	for n, val := range vals {
		o := rowAt + offs[n]
		switch vars[func() int {
			for i, v := range vars {
				if v.name == n {
					return i
				}
			}
			t.Fatalf("no var %s", n)
			return 0
		}()].typ {
		case typeDouble:
			binary.LittleEndian.PutUint64(b[o:], math.Float64bits(val))
		case typeFloat:
			binary.LittleEndian.PutUint32(b[o:], math.Float32bits(float32(val)))
		case typeInt:
			put(o, int(val))
		case typeBool:
			if val != 0 {
				b[o] = 1
			}
		}
	}
	return b
}

func TestParseLiveBlock(t *testing.T) {
	b := fakeBlock(t, map[string]float64{"SessionTime": 100, "IsOnTrack": 1, "LapCompleted": 3, "LapLastLapTime": 88.4567,
		"LapCurrentLapTime": 12.5, "FuelLevel": 41.5, "AirTemp": 23.9, "TrackTempCrew": 38.9, "dcBrakeBias": 56.5,
		"SessionTimeRemain": 1800, "SessionLapsTotal": 32767, "LapDistPct": 0.25, "Speed": 50, "PitSvFuel": 10,
		"PitSvLFP": 165.5, "PitSvRFP": 165.5, "PitSvLRP": 144.8, "PitSvRRP": 144.8, "dcTractionControl": 4, "PlayerTrackSurface": 3}, sessionSample)
	h := parseHeader(b)
	if !h.plausible(len(b)) {
		t.Fatalf("header %+v", h)
	}
	vars := parseVars(b[h.VarHeaderOffset:], h.NumVars, h.BufLen)
	st := &liveState{sess: ParseYAML(sessionText(b[h.SessionInfoOffset : h.SessionInfoOffset+h.SessionInfoLen])), sessionT: 99}
	r := row{vars: vars, b: b[h.Bufs[0].Offset:]}
	s := parseLive(r, st)
	tl := s.T
	if !s.OK || s.Status != 2 || !tl.Live || tl.Session != "practice" || tl.Car != "porsche992rgt3" || tl.Track != "spielberg gp" {
		t.Fatalf("sample %+v", s)
	}
	if tl.CompletedLaps != 3 || tl.LastLapMs != 88457 || tl.Fuel != 41.5 || !tl.TankKnown || tl.TankSize != 60 || tl.TC != 4 {
		t.Fatalf("laps/fuel %+v", tl)
	}
	if !tl.PitMenuKnown || math.Abs(tl.PitPressures[0]-24.0) > 0.1 || tl.SessionLaps != 0 || !tl.TimeLeftKnown || tl.SetupName != "race.sto" || tl.SetupChanged {
		t.Fatalf("pit %+v", tl)
	}
	if !tl.ValidKnown || !tl.ValidLap || s.Speed != 180 {
		t.Fatalf("valid/speed %+v %v", tl, s.Speed)
	}
	// an incident point makes the lap invalid
	b2 := fakeBlock(t, map[string]float64{"SessionTime": 101, "IsOnTrack": 1, "LapCompleted": 3, "PlayerCarMyIncidentCount": 1, "PlayerTrackSurface": 3}, sessionSample)
	s2 := parseLive(row{vars: vars, b: b2[h.Bufs[0].Offset:]}, st)
	if s2.T.ValidLap {
		t.Fatal("lap with an incident still valid")
	}
}

func TestReadIBTAndLearn(t *testing.T) {
	dir := t.TempDir()
	gamekit.DataDir = filepath.Join(dir, "data")
	os.MkdirAll(gamekit.DataDir, 0o755)
	defer func() { gamekit.DataDir = "" }()

	// an .ibt: the block plus the disk header (start date) after the header
	blk := fakeBlock(t, map[string]float64{}, sessionSample)
	ibt := append(append([]byte{}, blk[:headerSize]...), make([]byte, diskHeaderSize)...)
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	binary.LittleEndian.PutUint64(ibt[headerSize:], uint64(start.Unix()))
	shift := diskHeaderSize
	ibt = append(ibt, blk[headerSize:]...)
	h := parseHeader(ibt)
	binary.LittleEndian.PutUint32(ibt[20:], uint32(h.SessionInfoOffset+shift)) // everything moved by the disk header
	info, err := readIBT(strings.NewReader(string(ibt)), int64(len(ibt)))
	if err != nil || !info.Start.Equal(start) || playerCar(info.Session) != "porsche992rgt3" {
		t.Fatalf("ibt %+v %v", info, err)
	}

	setups := filepath.Join(dir, "setups")
	sto := filepath.Join(setups, "porsche992rgt3", "Spielberg", "race.sto")
	os.MkdirAll(filepath.Dir(sto), 0o755)
	content := fakeSto(make([]byte, 32), "")
	os.WriteFile(sto, content, 0o644)
	old := start.Add(-time.Hour)
	os.Chtimes(sto, old, old)

	g := New()
	res, err := g.Scan(setups)
	if err != nil || len(res.Cars) != 1 {
		t.Fatalf("scan %+v %v", res, err)
	}
	if f, _ := g.ParseSetup(content); len(f) != 1 {
		t.Fatalf("values before learning: %+v", f)
	}
	if !g.learnSession(info.Session, "telemetry", info.Start) {
		t.Fatal("nothing learned")
	}
	f, _ := g.ParseSetup(content)
	if len(f) < 5 {
		t.Fatalf("values after learning: %+v", f)
	}
	if n, _, c := g.CarInfo("porsche992rgt3"); n != "Porsche 911 GT3 R (992)" || c != "GT3" {
		t.Fatalf("car %q %q", n, c)
	}
	if n := g.TrackName("spielberg gp"); n != "Red Bull Ring – Grand Prix" {
		t.Fatalf("track %q", n)
	}
	if _, lat, _ := g.TrackPlace("spielberg gp"); lat != "47.220305" {
		t.Fatalf("lat %q", lat)
	}
	// a setup saved after the session: its values may differ, so a telemetry file doesn't describe it
	os.Chtimes(sto, start.Add(time.Hour), start.Add(time.Hour))
	content2 := fakeSto(make([]byte, 48), "")
	os.WriteFile(sto, content2, 0o644)
	os.Chtimes(sto, start.Add(time.Hour), start.Add(time.Hour))
	g.learnSession(info.Session, "telemetry", info.Start)
	if f, _ := g.ParseSetup(content2); len(f) != 1 {
		t.Fatal("values given to a setup saved after the session")
	}
}

func TestCamelWords(t *testing.T) {
	for in, want := range map[string]string{"LeftFrontTire": "Left front tire", "LastTempsOMI": "Last temps OMI", "ArbBlades": "Arb blades", "HeaveRate": "Heave rate"} {
		if got := camelWords(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func TestSetupTrack(t *testing.T) {
	g := New()
	for in, want := range map[string]string{"spielberg gp": "redbullring", "spa up": "spa", "nurburgring combinedshortb": "nurburgring", "roadatlanta full": "roadatlanta", "lagunaseca": "lagunaseca", "watkinsglen 2011 fullcourse": "watkins"} {
		if got := g.SetupTrack(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// A folder SetupMan makes for a track is read back as that track.
func TestTrackFolderRoundTrip(t *testing.T) {
	g := &Game{}
	for _, tr := range trackTable {
		if f := g.TrackFolder(tr.id); findTrack(f) != tr.id {
			t.Errorf("%s: folder %q reads as %q", tr.id, f, findTrack(f))
		}
	}
	if g.TrackFolder("any") != "" {
		t.Fatal("any")
	}
}
