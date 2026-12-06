package iracing

import "testing"

const sampleYAML = `---
WeekendInfo:
 TrackName: spa up
 TrackID: 163
 TrackLength: 6.9310 km
 TrackDisplayName: Circuit de Spa-Francorchamps
 TrackConfigName: Grand Prix Pits
 WeekendOptions:
  NumStarters: 0
 TelemetryOptions:
  TelemetryDiskFile: ""

SessionInfo:
 Sessions:
 - SessionNum: 0
   SessionLaps: unlimited
   SessionTime: 3600.0000 sec
   SessionType: Practice
   ResultsPositions:
   - Position: 1
     CarIdx: 0
   - Position: 2
     CarIdx: 3
   ResultsFastestLap:
   - CarIdx: 0
     FastestLap: 3
 - SessionNum: 1
   SessionType: Race

DriverInfo:
 DriverCarIdx: 0
 DriverSetupName: spa race.sto
 Drivers:
 - CarIdx: 0
   UserName: Some: Name #1
   CarPath: porsche992rgt3
   CarScreenName: Porsche 911 GT3 R (992)

CarSetup:
 UpdateCount: 2
 TiresAero:
  LeftFront:
   StartingPressure: 152 kPa
   LastTempsOMI: 30C, 31C, 32C
  AeroSettings:
   RearWingAngle: 7.0 deg
 Chassis:
  Front:
   ArbBlades: 3
`

func TestParseYAML(t *testing.T) {
	m := ParseYAML(sampleYAML)
	if got := m.PathStr("WeekendInfo", "TrackName"); got != "spa up" {
		t.Fatalf("track %q", got)
	}
	if got := m.PathStr("WeekendInfo", "TelemetryOptions", "TelemetryDiskFile"); got != "" {
		t.Fatalf("disk file %q", got)
	}
	ss := m.Map("SessionInfo").List("Sessions")
	if len(ss) != 2 || ss[0].Str("SessionType") != "Practice" || ss[1].Str("SessionType") != "Race" {
		t.Fatalf("sessions %+v", ss)
	}
	if rp := ss[0].List("ResultsPositions"); len(rp) != 2 || rp[1].Str("CarIdx") != "3" {
		t.Fatalf("results %+v", rp)
	}
	if fl := ss[0].List("ResultsFastestLap"); len(fl) != 1 || fl[0].Str("FastestLap") != "3" {
		t.Fatalf("fastest %+v", fl)
	}
	d := m.Map("DriverInfo").List("Drivers")
	if len(d) != 1 || d[0].Str("UserName") != "Some: Name #1" || d[0].Str("CarScreenName") != "Porsche 911 GT3 R (992)" {
		t.Fatalf("drivers %+v", d)
	}
	if m.PathStr("CarSetup", "TiresAero", "LeftFront", "LastTempsOMI") != "30C, 31C, 32C" || m.PathStr("CarSetup", "Chassis", "Front", "ArbBlades") != "3" {
		t.Fatalf("setup %+v", m.Map("CarSetup"))
	}
	if keys := m.Map("CarSetup"); keys[0].Key != "UpdateCount" || keys[1].Key != "TiresAero" || keys[2].Key != "Chassis" {
		t.Fatalf("order %+v", keys)
	}
}
