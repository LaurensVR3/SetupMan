package ace

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func values(t *testing.T, b []byte) map[string]float64 {
	t.Helper()
	var v []pbValue
	if err := decode(b, "", 0, &v); err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, x := range v {
		if x.isNum {
			out[x.path] = x.num
		}
	}
	return out
}

func TestEdit(t *testing.T) {
	g, src := New(), testFile()
	out, err := g.EditSetup(src, map[string]string{"1.1[1]": "58000", "4[2].1": "24.9", "4[0].2": "-3.4", "7.1": "62"})
	if err != nil {
		t.Fatal(err)
	}
	was, now := values(t, src), values(t, out)
	for p, v := range was {
		want := v
		switch p {
		case "1.1[1]":
			want = 58000
		case "4[2].1":
			want = 24.9
		case "4[0].2":
			want = -3.4
		case "7.1":
			want = 62
		}
		if math.Abs(now[p]-want) > 1e-5 {
			t.Errorf("%s = %v, want %v", p, now[p], want)
		}
	}
	if len(out) != len(src) {
		t.Errorf("length changed: %d, was %d", len(out), len(src))
	}
	// the same values again: the same bytes
	if back, err := g.EditSetup(out, map[string]string{"1.1[1]": "57400", "4[2].1": "24.4", "4[0].2": "-3", "7.1": "14"}); err != nil || !bytes.Equal(back, src) {
		t.Errorf("changing back does not give the original file: %v", err)
	}
	for path, val := range map[string]string{"4[0].1": "abc", "1.4.1": "0.5", "9": "1", "4[0].6": "1", "5.5": "99", "4[0].1 ": "25", "7.1": "-3", "1.2": "1e30"} {
		if _, err := g.EditSetup(src, map[string]string{path: val}); err == nil {
			t.Errorf("%s = %s was accepted", path, val)
		}
	}
	if _, err := g.EditSetup([]byte("not a setup"), map[string]string{"7.1": "5"}); err == nil {
		t.Error("a broken file was accepted")
	}
}

// Integer fields change length, so the length of every message around them must follow.
func TestEditInteger(t *testing.T) {
	inner := append(pb{}.f32(1, 5).tag(5, 0), 5) // 5.5 = 5 as an integer
	src := append([]byte(testFile()[:0]), pb{}.msg(1, pb{}.f32(2, 15)).msg(5, inner).msg(7, pb{}.f32(1, 14))...)
	out, err := New().EditSetup(src, map[string]string{"5.5": "300"})
	if err != nil {
		t.Fatal(err)
	}
	if v := values(t, out); v["5.5"] != 300 || v["5.1"] != 5 || v["7.1"] != 14 || len(out) != len(src)+1 {
		t.Errorf("%v, %d bytes (was %d)", v, len(out), len(src))
	}
	if _, err := New().EditSetup(src, map[string]string{"5.5": "1.5"}); err == nil {
		t.Error("half an integer was accepted")
	}
}

// Every setting of every real setup (local, not in the repository), changed one by one.
func TestEditRealFiles(t *testing.T) {
	root := os.Getenv("SETUPMAN_ACE_SETUPS")
	if root == "" {
		root = filepath.Join("..", "..", "..", "SampleSetups", "Assetto Corsa Evo", "Car Setups")
	}
	files, edits := 0, 0
	filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".carsetup") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files++
		fields, err := Parse(src)
		if err != nil {
			t.Fatal(p, err)
		}
		for _, f := range fields {
			if f.NoEdit || f.EditStep == 0 {
				continue
			}
			out, err := New().EditSetup(src, map[string]string{f.Path: strconv.FormatFloat(f.Num+f.EditStep, 'f', -1, 64)})
			if err != nil {
				t.Errorf("%s %s: %v", filepath.Base(p), f.Path, err)
				continue
			}
			edits++
			was, now := values(t, src), values(t, out)
			diff := 0
			for q := range was {
				if was[q] != now[q] {
					diff++
				}
			}
			if diff != 1 || len(was) != len(now) {
				t.Errorf("%s %s: %d values changed", filepath.Base(p), f.Path, diff)
			}
		}
		return nil
	})
	if files == 0 {
		t.Skip("no AC EVO setups here")
	}
	t.Logf("%d edits in %d files", edits, files)
}

// Toe and camber can go through zero (review 2026-11-30); other settings can't.
func TestEditThroughZero(t *testing.T) {
	src := append([]byte(nil), pb{}.msg(4, pb{}.f32(1, 25).f32(2, 0.1).f32(3, 0.02)).msg(4, pb{}.f32(1, 25).f32(2, -3)).msg(7, pb{}.f32(1, 14))...)
	out, err := New().EditSetup(src, map[string]string{"4[0].3": "-0.01", "4[0].2": "-0.2"})
	if err != nil {
		t.Fatal(err)
	}
	if v := values(t, out); math.Abs(v["4[0].3"]+0.01) > 1e-6 || math.Abs(v["4[0].2"]+0.2) > 1e-6 {
		t.Errorf("%v", v)
	}
	if _, err := New().EditSetup(src, map[string]string{"4[0].1": "-1"}); err == nil {
		t.Error("a tyre pressure below zero was accepted")
	}
}
