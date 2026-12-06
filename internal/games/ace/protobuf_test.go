package ace

import (
	"bytes"
	"testing"
)

// lenField is one length-delimited protobuf field.
func lenField(field byte, data []byte) []byte {
	return append([]byte{field<<3 | 2, byte(len(data))}, data...)
}

// Fields a newer AC EVO may write never make the setup unreadable (code review 2026-12-06, D-279).
func TestDecodeUnexpectedFields(t *testing.T) {
	// two anti-roll bar floats whose bytes also read as a small message: still the two floats
	arb := []byte{0x0D, 0xAA, 0xBB, 0xCC, 0xDD, 0x08, 0x81, 0x01}
	msg := lenField(1, lenField(1, arb))
	msg = append(msg, lenField(7, []byte("V2"))...)                    // a short name
	msg = append(msg, lenField(8, []byte("Nürburgring"))...)           // a name with an accent
	msg = append(msg, lenField(9, []byte{0xFF, 0x00, 0x01})...)        // bytes SetupMan can't read
	msg = append(msg, lenField(10, []byte{0x96, 0x01, 0x05, 0x07})...) // a packed list of whole numbers
	var out []pbValue
	if err := decode(msg, "", 0, &out); err != nil {
		t.Fatalf("refused: %v", err)
	}
	got := map[string]pbValue{}
	for _, v := range out {
		got[v.path] = v
	}
	if _, ok := got["1.1[0]"]; !ok {
		t.Errorf("anti-roll bars not read as floats: %+v", out)
	}
	if _, ok := got["1.1[1]"]; !ok {
		t.Errorf("rear anti-roll bar missing: %+v", out)
	}
	if got["7"].text != "V2" || got["8"].text != "Nürburgring" {
		t.Errorf("names: %+v", out)
	}
	if _, ok := got["9"]; ok {
		t.Error("unreadable bytes shown as a value")
	}
	// changing the anti-roll bar keeps every other byte, the unknown fields included
	want := map[string]float64{"1.1[0]": 50000}
	done := map[string]bool{}
	res, err := reencode(msg, "", 0, want, done)
	if err != nil || !done["1.1[0]"] {
		t.Fatalf("write: %v %v", err, done)
	}
	if len(res) != len(msg) || !bytes.Equal(res[len(res)-20:], msg[len(msg)-20:]) {
		t.Error("other bytes changed")
	}
	var back []pbValue
	decode(res, "", 0, &back)
	for _, v := range back {
		if v.path == "1.1[0]" && v.num != 50000 {
			t.Errorf("written %v", v.num)
		}
	}
}
