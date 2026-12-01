package privatelog

import (
	"bytes"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	c := newCleaner(`C:\Users\Alex Driver`, "ALEXRIG01")
	for in, want := range map[string]string{
		`telemetry acc: 1 files indexed (C:\Users\Alex Driver\Documents\Assetto Corsa Competizione\MoTeC)`: `telemetry acc: 1 files indexed (%USERPROFILE%\Documents\Assetto Corsa Competizione\MoTeC)`,
		`open c:/users/alex driver/x.json: denied`:                                                         `open %USERPROFILE%/x.json: denied`,
		`restored from C:\Users\Someone Else\Documents\a`:                                                  `restored from C:\Users\[user]\Documents\a`,
		`backup folder: backup made in \\nas\home\Alex\SetupMan backups\ALEXRIG01`:                         `backup folder: backup made in [network folder]`,
		`The backup folder can't be reached: \\nas\home\Alex`:                                              `The backup folder can't be reached: [network folder]`,
		`backup made in E:\SetupMan backups\AlexRig01`:                                                     `backup made in E:\SetupMan backups\%COMPUTERNAME%`,
		`read tcp 192.168.1.20:51000: reset`:                                                               `read tcp [address]:51000: reset`,
		`listening on 127.0.0.1:8765`:                                                                      `listening on 127.0.0.1:8765`,
		`SetupMan 1.0.0 (16893b8) starting`:                                                                `SetupMan 1.0.0 (16893b8) starting`,
		`rec ACC: lap 16 1:41.295 fuel used 2.66 L; pit menu 46 L, 25.9 25.4 25.6 25.3 psi`:                `rec ACC: lap 16 1:41.295 fuel used 2.66 L; pit menu 46 L, 25.9 25.4 25.6 25.3 psi`,
		`setup recognised as "BGK R 1818 1.10.4" from the values`:                                          `setup recognised as "BGK R 1818 1.10.4" from the values`,
		`AC Rally setup "0.9.1.26 test"`:                                                                   `AC Rally setup "0.9.1.26 test"`,
	} {
		if got := c.clean(in); got != want {
			t.Errorf("%s\n got  %s\n want %s", in, got, want)
		}
	}
	// no home folder or computer name known: nothing breaks
	if got := newCleaner("", "").clean("SetupMan is stopping"); got != "SetupMan is stopping" {
		t.Error(got)
	}
	var b bytes.Buffer
	w := writer{&b, c}
	if n, err := w.Write([]byte("in C:\\Users\\Alex Driver\\x\n")); err != nil || n != 26 || strings.Contains(b.String(), "Alex") {
		t.Error(n, err, b.String())
	}
}
