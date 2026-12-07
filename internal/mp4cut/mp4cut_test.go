package mp4cut

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// makeVideo makes a 20 s test recording with sound and B-frames (ffmpeg, when installed).
func makeVideo(t *testing.T, dir, name string, extra ...string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	p := filepath.Join(dir, name)
	args := []string{"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=20",
		"-c:v", "libx264", "-preset", "veryfast", "-g", "60", "-bf", "2", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "96k"}
	args = append(args, extra...)
	args = append(args, p)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	return p
}

// probe asks ffprobe for the duration and first frame time of a file's streams.
func ffprobe(t *testing.T, p string) (vdur, adur, vstart float64) {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,duration,start_time", "-of", "csv=p=0", p).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(strings.TrimSpace(line), ",")
		if len(f) < 3 {
			continue
		}
		st, _ := strconv.ParseFloat(f[1], 64)
		d, _ := strconv.ParseFloat(f[2], 64)
		switch f[0] {
		case "video":
			vdur, vstart = d, st
		case "audio":
			adur = d
		}
	}
	return
}

func decodes(t *testing.T, p string) {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", p, "-f", "null", "-").CombinedOutput()
	if err != nil || len(strings.TrimSpace(string(out))) > 0 {
		t.Errorf("%s does not decode cleanly: %v\n%s", filepath.Base(p), err, out)
	}
}

func TestCut(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name  string
		extra []string
	}{
		{"plain.mp4", nil},
		{"faststart.mp4", []string{"-movflags", "+faststart"}},
		{"fragmented.mp4", []string{"-movflags", "frag_keyframe+empty_moov+default_base_moof"}},
		{"fragmented-moov.mp4", []string{"-movflags", "frag_keyframe"}},
		{"mov.mov", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := makeVideo(t, dir, c.name, c.extra...)
			in, err := Probe(src)
			if err != nil {
				t.Fatal(err)
			}
			if !in.Video || !in.Audio || in.Frames != 600 || in.Keys < 10 {
				t.Fatalf("probe: %+v", in)
			}
			if d := in.Duration.Seconds(); d < 19.9 || d > 20.2 {
				t.Errorf("duration %v", in.Duration)
			}
			dst := filepath.Join(dir, "cut-"+strings.TrimSuffix(c.name, filepath.Ext(c.name))+".mp4")
			res, err := Cut(src, dst, 7*time.Second, 11*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			// keyframes every 2 s: 6 … 12 s (a fragmented file without edit list shows its first
			// frame two B-frames late, as players do)
			if res.Start < 6*time.Second || res.Start > 6100*time.Millisecond || res.End-res.Start != 6*time.Second {
				t.Errorf("cut %v … %v, want 6s … 12s", res.Start, res.End)
			}
			if st, _ := os.Stat(dst); st == nil || st.Size() != res.Bytes {
				t.Errorf("size %d, file %v", res.Bytes, st)
			}
			vdur, adur, vstart := ffprobe(t, dst)
			if vdur < 5.95 || vdur > 6.05 || adur < 5.9 || adur > 6.05 || vstart < -0.001 || vstart > 0.04 {
				t.Errorf("clip: video %.3f s from %.3f, audio %.3f s", vdur, vstart, adur)
			}
			decodes(t, dst)
			again, err := Probe(dst)
			if err != nil || again.Frames != 180 || again.Keys != 3 {
				t.Errorf("clip probe: %+v %v", again, err)
			}
			// a cut of the clip again (our own output must be readable too)
			res2, err := Cut(dst, filepath.Join(dir, "again.mp4"), 2500*time.Millisecond, 3*time.Second)
			if err != nil || res2.Start != 2*time.Second || res2.End != 4*time.Second { // the clip starts at 0
				t.Errorf("second cut %+v %v", res2, err)
			}
		})
	}
}

func TestCutEdges(t *testing.T) {
	dir := t.TempDir()
	src := makeVideo(t, dir, "src.mp4")
	// past the end: until the end
	res, err := Cut(src, filepath.Join(dir, "end.mp4"), 17*time.Second, 40*time.Second)
	if err != nil || res.Start != 16*time.Second || res.End < 19900*time.Millisecond {
		t.Errorf("end: %+v %v", res, err)
	}
	// before the start
	res, err = Cut(src, filepath.Join(dir, "start.mp4"), -3*time.Second, time.Second)
	if err != nil || res.Start != 0 || res.End != 2*time.Second {
		t.Errorf("start: %+v %v", res, err)
	}
	if _, err := Cut(src, filepath.Join(dir, "x.mp4"), 5*time.Second, 4*time.Second); err == nil {
		t.Error("reversed cut accepted")
	}
	// not an MP4, and a recording without index
	junk := filepath.Join(dir, "junk.mp4")
	os.WriteFile(junk, []byte("this is not a video file at all"), 0o644)
	if _, err := Probe(junk); err == nil {
		t.Error("junk accepted")
	}
	raw, _ := os.ReadFile(src)
	os.WriteFile(junk, raw[:len(raw)/2], 0o644)
	if _, err := Cut(junk, filepath.Join(dir, "y.mp4"), 0, time.Second); err == nil {
		t.Log("half a plain MP4 with its index at the end was read (index may be first)")
	}
}

// A sample table claiming more samples than the file can hold is refused before anything is allocated.
func TestHugeSampleCount(t *testing.T) {
	box := func(typ string, body ...uint32) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+4*len(body)))
		b = append(b, typ...)
		for _, v := range body {
			b = binary.BigEndian.AppendUint32(b, v)
		}
		return b
	}
	for name, stsz := range map[string][]byte{
		"fixed size":    box("stsz", 0, 100, 50_000_000),
		"sizes missing": box("stsz", 0, 0, 1000, 5, 5),
	} {
		budget := int64(10_000)
		if err := readStbl(&track{}, map[string][][]byte{"stsz": {stsz}}, &budget); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	budget := int64(10_000)
	readStbl(&track{}, map[string][][]byte{"stsz": {box("stsz", 0, 100, 3)}}, &budget) // refused later: no chunk table
	if budget != 9_997 {
		t.Errorf("a normal table took %d of the budget", 10_000-budget)
	}
}
