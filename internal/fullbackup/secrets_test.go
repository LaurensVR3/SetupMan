package fullbackup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The OBS password stays on this PC like the network PIN and the MapTiler key: not in the copy, and
// this PC's own comes back on restore.
func TestOBSPasswordStaysOnThisPC(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	own := `{"mapTilerKey":"k","network":{"pin":"1234"},"video":{"enabled":true,"address":"localhost:4455","password":"secret"}}`
	if err := os.WriteFile(p, []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	out := WithoutSecrets(p)
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	v := m["video"].(map[string]any)
	if _, ok := v["password"]; ok || v["address"] != "localhost:4455" || m["mapTilerKey"] != nil {
		t.Fatalf("copy: %s", out)
	}
	back := WithSecrets(out, p)
	json.Unmarshal(back, &m)
	if m["video"].(map[string]any)["password"] != "secret" || m["mapTilerKey"] != "k" {
		t.Fatalf("restored: %s", back)
	}
	if b := dropSecrets([]byte(own)); string(b) == "" || json.Unmarshal(b, &m) != nil || m["video"].(map[string]any)["password"] != nil {
		t.Fatalf("move: %s", b)
	}
}
