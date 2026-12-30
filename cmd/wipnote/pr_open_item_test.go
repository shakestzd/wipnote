package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
)

// Every run names the item of the branch, and --check records nothing.
func TestPROpen_NamesTheItem(t *testing.T) {
	p := newPRProject(t)
	named := p.id + ` "A feature"`
	out, err := p.open(merge, "--check")
	if err != nil || strings.Count(out, p.id) != 1 || !strings.Contains(out, "topic has no work item yet. wipnote pr open records it under your active item "+named) {
		t.Errorf("before a record: %v\n%s", err, out)
	}
	if got := gitlink.ItemOf(p.store, "topic"); got != "" {
		t.Errorf("--check recorded %s", got)
	}
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	if out, err = p.open(merge, "--check"); err != nil || !strings.Contains(out, "The branch topic belongs to "+named+".\n") {
		t.Errorf("with a record: %v\n%s", err, out)
	}
	t.Setenv("WIPNOTE_SESSION_ID", "another-session")
	p.git("switch", "-q", "-c", "other")
	if out, err = p.open(merge, "--check"); err != nil || !strings.Contains(out, "No work item owns the branch other.") {
		t.Errorf("no item at all: %v\n%s", err, out)
	}
}

// --item corrects a record that another active item made. The review and the
// ticket then are the named item's, and GitHub hears of neither.
func TestPROpen_ItemReplacesTheRecord(t *testing.T) {
	p := newPRProject(t)
	wrong := p.id
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	p.claim()
	p.amend("b.go", "package a\n\nvar one = 2\n")
	for _, bad := range [][]string{{"--item", "feat-99999999"}, {"--item", p.id, "--check"}} {
		if out, err := p.open(merge, bad...); err == nil || gitlink.ItemOf(p.store, "topic") != wrong {
			t.Errorf("%q: err %v, item %s\n%s", bad, err, gitlink.ItemOf(p.store, "topic"), out)
		}
	}
	out, err := p.open(merge, "--item", p.id)
	if err != nil || !strings.Contains(out, "The branch topic was recorded under "+wrong+` "A feature", and --item replaced it.`) ||
		!strings.Contains(out, "The branch topic belongs to "+p.id) {
		t.Fatalf("err %v\n%s", err, out)
	}
	if got := gitlink.ItemOf(p.store, "topic"); got != p.id || len(p.notes()) != 1 {
		t.Errorf("the branch is recorded under %s, and %s has %d reviews", got, p.id, len(p.notes()))
	}
	public := p.file("calls") + p.file("body") + p.git("log", "--format=%B%n%an%n%cn", "topic") + p.git("diff", "main", "topic") + p.git("ls-remote", "origin")
	for _, id := range []string{wrong, p.id} {
		if strings.Contains(public, id) {
			t.Errorf("%s became public:\n%s", id, public)
		}
	}
	if out, err = p.open(merge, "--item", p.id); err != nil || strings.Contains(out, "replaced") {
		t.Errorf("the same item again: %v\n%s", err, out)
	}
}

// The item is recorded although a finding stops the run, so the next one needs
// no flag.
func TestPROpen_ItemIsRecordedBeforeTheChecks(t *testing.T) {
	p := newPRProject(t)
	t.Setenv("WIPNOTE_SESSION_ID", "another-session")
	p.git("commit", "-q", "--allow-empty", "-m", "fixup! feat: add one")
	if out, err := p.open(merge, "--item", p.id); err == nil || gitlink.ItemOf(p.store, "topic") != p.id || !strings.Contains(out, "[fix-commit]") {
		t.Errorf("err %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(p.store, ".wipnote", gitlink.FileName), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := p.open(merge, "--check"); err == nil || !strings.Contains(err.Error(), gitlink.FileName) {
		t.Errorf("err %v, want the broken record named", err)
	}
}
