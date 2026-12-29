package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigEmbeddedRollback(t *testing.T) {
	old := []byte(`{"args":["--key=<redacted>"],"url":"https://%3Credacted%3E@example.org/?x=%3Credacted%3E","command":"TOKEN=<redacted>"}`)
	live := []byte(`{"args":["--key=plantArg"],"url":"https://plantUser@example.org/?x=plantURL","command":"TOKEN=plantHook"}`)
	b, err := restoreJSON(old, live, false)
	if err != nil || bytes.Count(b, []byte("plant")) != 4 {
		t.Fatal("embedded credentials lost")
	}
}

func savedRollback(t *testing.T, name, old, live string) (Versions, string) {
	t.Helper()
	s, _ := storeFixture(t)
	v := Versions{s, t.TempDir(), t.TempDir()}
	protectFixture(t, v.Home, v.Project)
	path := fixture(t, v.Home, name, old)
	if _, err := v.Snapshot("baseline"); err != nil {
		t.Fatal(err)
	}
	fixture(t, v.Home, name, live)
	return v, path
}

func TestConfigRollbackAssignments(t *testing.T) {
	v, path := savedRollback(t, ".claude/hooks/run.sh", "echo old\nexport API_KEY=plantA\nTOKEN=plantB\n", "export TOKEN=plantC\nAPI_KEY=plantD\necho new\n")
	if _, err := v.Rollback("HEAD", path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "echo old\nAPI_KEY=plantD\nexport TOKEN=plantC\n" {
		t.Fatal("live assignments lost")
	}
}

func TestConfigRollbackRefusals(t *testing.T) {
	for _, c := range []struct{ name, file, old, live, want string }{
		{"missing", ".claude/commands/run.md", "ok\nTOKEN=plant\n", "other", "line 2"},
		{"textMarker", ".claude/hooks/run.sh", "TOKEN=plant", "TOKEN=<redacted>", "marker"},
		{"jsonMarker", ".claude/settings.json", `{"token":"plant"}`, `{"token":"<redacted>"}`, "marker"},
		{"array", ".claude/settings.json", `{"server":{"args":["--token","plant"]}}`, `{"server":{"args":["--token"]}}`, "server.args[1]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, path := savedRollback(t, c.file, c.old, c.live)
			_, err := v.Rollback("HEAD", path)
			b, _ := os.ReadFile(path)
			if err == nil || !strings.Contains(err.Error(), c.want) || string(b) != c.live {
				t.Fatal("expected refusal without writing", err)
			}
		})
	}
}

func TestConfigRollbackAtomicMode(t *testing.T) {
	v, path := savedRollback(t, ".claude/hooks/run.sh", "echo old", "echo new")
	if err := os.Chmod(path, 0751); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	if _, err := v.Rollback("HEAD", path); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || after.Mode().Perm() != 0751 || os.SameFile(before, after) {
		t.Fatal("expected replacement preserving executable mode")
	}
}

func TestConfigRollbackConcurrentChange(t *testing.T) {
	path := fixture(t, t.TempDir(), "state.json", `{"revision":2}`)
	err := (Entry{root: filepath.Dir(path), Path: path}).apply("rollback", []byte(`{"revision":1}`), []byte("{}"))
	b, _ := os.ReadFile(path)
	if err == nil || !strings.Contains(err.Error(), "changed") || string(b) != `{"revision":2}` {
		t.Fatal("overwrote concurrent edit")
	}
}
