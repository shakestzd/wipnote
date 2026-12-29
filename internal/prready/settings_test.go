package prready

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	if s, err := LoadSettings(dir); err != nil || s.MaxCommits != DefaultMaxCommits || len(s.Off) != 0 {
		t.Fatalf("defaults %+v err %v", s, err)
	}
	set := func(text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, ".wipnote"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set(`{"pr":{"maxCommits":3,"off":["file-twice"]}}`)
	s, err := LoadSettings(dir)
	if err != nil || s.MaxCommits != 3 {
		t.Fatalf("settings %+v err %v", s, err)
	}
	f := newFixture(t)
	f.write("base.go", "package a\n\nfunc a() {\n\tone(1)\n\ttwo()\n}\n")
	f.commit("change one")
	f.write("base.go", "package a\n\nfunc a() {\n\tone(1)\n\ttwo(2)\n}\n")
	f.commit("change two")
	in := f.input()
	in.Off = s.Off
	if got := Check(in); len(got) != 0 {
		t.Errorf("a rule that is off found %+v", got)
	}
	set(`{"pr":{"off":["file-twise"]}}`)
	if _, err := LoadSettings(dir); err == nil || !strings.Contains(err.Error(), "file-twise") {
		t.Errorf("err %v, want the unknown rule named", err)
	}
}

// The input holds what the store of owner says, and without a store there is
// no id to know.
func TestNewInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner := t.TempDir()
	if err := os.MkdirAll(filepath.Join(owner, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"config.json": `{"pr":{"maxCommits":3}}`, "features/feat-11111111.html": "x"} {
		if err := os.WriteFile(filepath.Join(owner, ".wipnote", name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in, err := NewInput(owner, Branch{Name: "topic"})
	if err != nil || in.MaxCommits != 3 || in.Branch.Name != "topic" || in.KnownID("see feat-11111111") != "feat-11111111" || in.KnownID("see feat-22222222") != "" {
		t.Errorf("input %+v, %v", in, err)
	}
	in, err = NewInput("", Branch{})
	if err != nil || in.MaxCommits != DefaultMaxCommits || in.StoreIDs || in.KnownID("see feat-11111111") != "" {
		t.Errorf("without a store: %+v, %v", in, err)
	}
	if err := os.WriteFile(filepath.Join(owner, ".wipnote", "config.json"), []byte(`{"pr":{"off":["nope"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewInput(owner, Branch{}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("err %v, want the unknown rule named", err)
	}
}

func TestOverrides(t *testing.T) {
	for _, bad := range []string{"file-twice", "file-twice=", "file-twice=  ", "nope=because"} {
		if _, err := ParseOverrides([]string{bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	o, err := ParseOverrides([]string{"file-twice=two\nsteps = clearer"})
	if err != nil {
		t.Fatal(err)
	}
	all := []Finding{{Rule: RuleFile}, {Rule: RuleItemID}}
	open, overridden := o.Split(all)
	if len(open) != 1 || open[0].Rule != RuleItemID || len(overridden) != 1 {
		t.Fatalf("open %+v overridden %+v", open, overridden)
	}
	if got := o.Describe(overridden); !strings.Contains(got, "- file-twice: two steps = clearer\n") {
		t.Errorf("description %q", got)
	}
	if got := o.Describe(nil); got != "" {
		t.Errorf("description %q for an override nothing needed", got)
	}
}

// A repository without a store is judged by the user's settings, and not by
// those of the project that the command starts in.
func TestNewInput_WithoutAStoreReadsNoProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	for name, body := range map[string]string{"config.json": `{"pr":{"maxCommits":2,"hooks":true}}`, "features/feat-11111111.html": "x"} {
		file := filepath.Join(dir, ".wipnote", name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in, err := NewInput("", Branch{})
	if err != nil || in.MaxCommits != DefaultMaxCommits || in.Hooks != nil || in.StoreIDs || in.KnownID("see feat-11111111") != "" {
		t.Errorf("input %+v, err %v: want the defaults", in, err)
	}
}
