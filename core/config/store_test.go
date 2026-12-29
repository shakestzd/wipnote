package config

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func storeFixture(t *testing.T) (*Store, string) {
	t.Helper()
	home := t.TempDir()
	protectFixture(t, home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := filepath.Join(home, "config")
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func fixtureGit(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	protectFixture(t, root)
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func saveFixture(t *testing.T, s *Store, entries []StoreEntry, message, source string) {
	t.Helper()
	protectFixture(t, s.root)
	if changed, err := s.Save(entries, message, source); err != nil || !changed {
		t.Fatalf("save changed=%v err=%v", changed, err)
	}
}

func TestStoreSave(t *testing.T) {
	s, root := storeFixture(t)
	if versions, err := s.Log("", 0); err != nil || len(versions) != 0 {
		t.Fatal("initial log", err)
	}
	entries := []StoreEntry{{"user/file", []byte("first\n")}}
	saveFixture(t, s, entries, "initial", "wipnote")
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := s.Save(entries, "again", "external"); err != nil || changed {
		t.Fatal("no-op", err)
	}
	if got := string(fixtureGit(t, root, "rev-list", "--count", "HEAD")); got != "1\n" {
		t.Fatal(got)
	}
	if got := string(fixtureGit(t, root, "log", "-1", "--format=%B")); !strings.Contains(got, "Source: wipnote\n") {
		t.Fatal(got)
	}
}

func TestStoreScopes(t *testing.T) {
	s, root := storeFixture(t)
	project := ProjectScope("/example/my.project")
	if project != "projects/-example-my-project" {
		t.Fatal(project)
	}
	saveFixture(t, s, []StoreEntry{{project + "/local", []byte("p")}}, "project", "wipnote")
	saveFixture(t, s, []StoreEntry{{"user/old", nil}, {"user/keep", nil}}, "user", "wipnote")
	saveFixture(t, s, []StoreEntry{{"user/keep", nil}}, "remove", "wipnote")
	if got := string(fixtureGit(t, root, "ls-files")); got != "projects/-example-my-project/local\nuser/keep\n" {
		t.Fatal(got)
	}
	if changed, err := s.SaveScope("user", nil, "clear", "wipnote"); err != nil || !changed {
		t.Fatal("clear", err)
	}
	if got := string(fixtureGit(t, root, "ls-files")); got != "projects/-example-my-project/local\n" {
		t.Fatal(got)
	}
}

func TestStoreHistory(t *testing.T) {
	s, root := storeFixture(t)
	const file = "user/file"
	saveFixture(t, s, []StoreEntry{{file, []byte("one\n")}, {"user/other", nil}}, "initial", "wipnote")
	saveFixture(t, s, []StoreEntry{{file, []byte("two\n")}, {"user/other", []byte("extra")}}, "outside", "external")
	versions, err := s.Log("", 0)
	if err != nil || len(versions) != 2 {
		t.Fatal("history", err)
	}
	b, a := versions[0], versions[1]
	if b.Source != "external" || b.Message != "outside" || b.Time.IsZero() || a.Source != "wipnote" {
		t.Fatal(versions)
	}
	if v, err := s.Log(file, 1); err != nil || len(v) != 1 || v[0].ID != b.ID {
		t.Fatal(v, err)
	}
	if v, err := s.Log("user/missing", 0); err != nil || len(v) != 0 {
		t.Fatal(v, err)
	}
	if data, err := s.Get(a.ID, file); err != nil || string(data) != "one\n" {
		t.Fatal("get", err)
	}
	diff, err := s.Diff(a.ID, b.ID, file)
	if err != nil || !strings.Contains(diff, "-one\n+two\n") || strings.Contains(diff, "extra") {
		t.Fatal(diff, err)
	}
	if err := os.WriteFile(filepath.Join(root, file), []byte("three\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if diff, err := s.Diff(b.ID, "", ""); err != nil || !strings.Contains(diff, "-two\n+three\n") {
		t.Fatal(diff, err)
	}
}

func TestStoreRejectsSecretsBeforeWriting(t *testing.T) {
	s, root := storeFixture(t)
	for _, data := range []string{`{"ENV":{"KEY":"fixture"}}`, `{"env":{"KEY":"fixture"}}`, `{"mcpServers":{"x":{"headers":{"KEY":123}}}}`, `[{"env":{"KEY":false}}]`, `{"env":{"KEY":"fixture","KEY":"<redacted>"}}`} {
		_, err := s.Save([]StoreEntry{{"user/first", nil}, {"user/settings.json", []byte(data)}}, "bad", "external")
		if err == nil || !strings.Contains(err.Error(), "user/settings.json") || !strings.Contains(err.Error(), "KEY") || strings.Contains(err.Error(), "fixture") {
			t.Fatal("expected safe path and key error")
		}
	}
	if _, err := os.Stat(filepath.Join(root, "user")); !os.IsNotExist(err) {
		t.Fatal("partial write")
	}
}

func TestStoreMarkerObjectScan(t *testing.T) {
	s, root := storeFixture(t)
	raw := []byte(`{"env":{"KEY":"synthetic-canary"},"Args":["--token","synthetic-canary","--url=https://u:synthetic-canary@example.org"],"command":"curl -H 'Authorization: Bearer synthetic-canary'","script":"echo ok && export TOKEN=synthetic-canary"}`)
	filtered, err := Filter(raw)
	if err != nil {
		t.Fatal(err)
	}
	saveFixture(t, s, []StoreEntry{{"user/settings.json", filtered}}, "filtered", "wipnote")
	objects := fixtureGit(t, root, "cat-file", "--batch-all-objects", "--batch")
	if !bytes.Contains(objects, []byte(`"KEY": "<redacted>"`)) || bytes.Contains(objects, []byte("synthetic-canary")) {
		t.Fatal("object scan failed")
	}
}

func TestStoreSafety(t *testing.T) {
	s, root := storeFixture(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "user")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"user/../escape", "/tmp/file", ".git/config", "projects/file", "user/link"} {
		if _, err := s.Save([]StoreEntry{{path, nil}}, "bad", "wipnote"); err == nil {
			t.Fatal(path)
		}
	}
	if _, err := s.Save([]StoreEntry{{"projects/p/file", nil}}, "bad", "unknown"); err == nil {
		t.Fatal("source")
	}
}
