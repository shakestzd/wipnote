package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUndoRefusesWhatItCannotTrust(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/settings.json", `{"model":"a"}`)
	done, err := c.Write(Edit{Verb: "set", Path: path, Key: "model", Value: `"b"`})
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(c.home.given, backupDir, done.Undo+undoExt)
	good := readFile(t, record)
	for name, damage := range map[string]func(){
		"not JSON":       func() { fixture(t, filepath.Dir(record), filepath.Base(record), "{") },
		"another backup": func() { rewrite(t, record, good, `"Backup":"`, `"Backup":"../`) },
		"another file":   func() { rewrite(t, record, good, `settings.json"`, `../../x.json"`) },
		"gone":           func() { _ = os.Remove(path) },
		"hard link":      func() { _ = os.Link(path, path+"2") },
		"backup changed": func() {
			fixture(t, filepath.Dir(done.Backup), filepath.Base(done.Backup), `{"model":"c"}`)
		},
	} {
		if err := os.WriteFile(record, []byte(good), 0o600); err != nil {
			t.Fatal(err)
		}
		backup := readFile(t, done.Backup)
		damage()
		if _, err := c.Undo(done.Undo); err == nil {
			t.Error(name)
		}
		_ = os.Remove(path + "2")
		_ = os.WriteFile(done.Backup, []byte(backup), 0o600)
		_ = os.WriteFile(path, []byte("{\"model\":\"b\"}"), 0o600)
	}
	_ = os.WriteFile(record, []byte(good), 0o600)
	if _, err := c.Undo(done.Undo); err != nil || readFile(t, path) != `{"model":"a"}` {
		t.Error("a sound record", err)
	}
}

func rewrite(t *testing.T, path, text, old, next string) {
	t.Helper()
	if !strings.Contains(text, old) {
		t.Fatalf("%q is not in the record", old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(text, old, next, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The undo compares again at the last moment, like every write.
func TestUndoKeepsAnEditMadeMeanwhile(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/rules/a.md", "one")
	done, err := c.Write(Edit{Verb: "replace", Path: path, Value: "two"})
	if err != nil {
		t.Fatal(err)
	}
	real := exchange
	t.Cleanup(func() { exchange = real })
	first := true
	exchange = func(dir *os.Root, a, b string) error {
		if first {
			first = false
			fixture(t, c.project.given, ".claude/rules/a.md", "later")
		}
		return real(dir, a, b)
	}
	if _, err := c.Undo(done.Undo); err == nil || readFile(t, path) != "later" {
		t.Error("the undo lost an edit", err)
	}
}

func TestNothingToChangeSaysSo(t *testing.T) {
	const body = `{"model":"a","env":{"A":"1"}}`
	c, _ := newHistory(t)
	path := fixture(t, c.home.given, ".claude/settings.json", body)
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	done, err := c.Rollback("HEAD", path, false)
	if err != nil || done.Diff != "unchanged\n" || done.Undo != "" || readFile(t, path) != body {
		t.Errorf("%+v %v", done, err)
	}
}
