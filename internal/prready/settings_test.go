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
