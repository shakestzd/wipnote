package oneshot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// bug-dbcf915b: the seed adds the folder and keeps every other key.
func TestPreseedAntigravity_AddsFolderAndKeepsOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "antigravity-cli", "settings.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	before := `{"statusLine":{"command":"x"},"trustedWorkspaces":["/a"],"big":12345678901234567890}`
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := preseedAntigravity(path, "/work/b"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var got struct {
		StatusLine        map[string]string `json:"statusLine"`
		TrustedWorkspaces []string          `json:"trustedWorkspaces"`
		Big               json.Number       `json:"big"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.TrustedWorkspaces, []string{"/a", "/work/b"}) || got.StatusLine["command"] != "x" || got.Big != "12345678901234567890" {
		t.Fatalf("settings = %s", raw)
	}
	if err := preseedAntigravity(path, "/work/b"); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); string(again) != string(raw) {
		t.Fatalf("a second seed rewrote the file:\n%s", again)
	}
}

func TestPreseedAntigravity_CreatesAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "antigravity-cli", "settings.json")
	if err := preseedAntigravity(path, "/work/b"); err != nil {
		t.Fatal(err)
	}
	var got map[string][]string
	raw, _ := os.ReadFile(path)
	if json.Unmarshal(raw, &got) != nil || !slices.Equal(got["trustedWorkspaces"], []string{"/work/b"}) {
		t.Fatalf("settings = %s", raw)
	}
}

// A file the seed cannot read as settings is never rewritten.
func TestPreseedAntigravity_LeavesABadFileAlone(t *testing.T) {
	for _, bad := range []string{"not json", `["a"]`, `{"trustedWorkspaces":"/a"}`} {
		path := filepath.Join(t.TempDir(), "settings.json")
		_ = os.WriteFile(path, []byte(bad), 0o600)
		if err := preseedAntigravity(path, "/work/b"); err == nil {
			t.Fatalf("%q: no error", bad)
		}
		if raw, _ := os.ReadFile(path); string(raw) != bad {
			t.Fatalf("%q was rewritten to %s", bad, raw)
		}
	}
	if err := preseedAntigravity(filepath.Join(t.TempDir(), "s.json"), ""); err == nil {
		t.Fatal("an empty folder was accepted")
	}
}
