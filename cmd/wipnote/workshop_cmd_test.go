package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

func runWorkshop(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := workshopCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

// A search stays in its own project. --all finds a tool of another project by a
// word in its text, and names that project.
func TestWorkshop_FindStaysInTheProjectWithoutAll(t *testing.T) {
	p := newExternalProject(t)
	p.store(t)
	out, _, err := runWorkshop(t, "new", "sync-tool", "--purpose", "Copy rows between stores")
	if err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSpace(out)
	name, _ := paths.WorkshopProject(p.code)
	if dir != filepath.Join(p.base, "home", ".wipnote", "workshop", name, "sync-tool") {
		t.Fatalf("new printed %q", out)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("def upload(): pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(p.base, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	extGit(t, other, "init", "-q")
	if out, _, err = runWorkshop(t, "find", "upload"); err != nil || !strings.Contains(out, dir) || strings.Contains(out, "("+p.code+")") {
		t.Errorf("find in the tool's own project: %v\n%s", err, out)
	}
	t.Chdir(other)
	if out, _, err = runWorkshop(t, "find", "upload"); err != nil || strings.Contains(out, "sync-tool") {
		t.Errorf("find without --all shows another project's entry: %v\n%s", err, out)
	}
	out, _, err = runWorkshop(t, "find", "--all", "upload")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(" + p.code + ")", "Copy rows between stores", filepath.Join(dir, "main.py") + ":1: def upload(): pass"} {
		if !strings.Contains(out, want) {
			t.Errorf("find printed no %q:\n%s", want, out)
		}
	}
	out, _, err = runWorkshop(t, "find", "upload", "--all", "--json", "--limit", "1")
	var hits []map[string]any
	if err != nil || json.Unmarshal([]byte(out), &hits) != nil || len(hits) != 1 || hits[0]["path"] != dir || hits[0]["kind"] != "workshop" {
		t.Errorf("find --json: %v\n%s", err, out)
	}
	if out, _, err = runWorkshop(t, "list"); err != nil || strings.Contains(out, "sync-tool") {
		t.Errorf("list shows another project's entry: %v\n%s", err, out)
	}
	if out, _, err = runWorkshop(t, "list", "--all"); err != nil || !strings.Contains(out, "sync-tool") || !strings.Contains(out, dir) || !strings.Contains(out, "("+p.code+")") {
		t.Errorf("list --all: %v\n%s", err, out)
	}
	if out, _, err = runWorkshop(t, "show", "sync-tool"); err != nil || !strings.Contains(out, dir) || !strings.Contains(out, "main.py") {
		t.Errorf("show from another project: %v\n%s", err, out)
	}
	if _, _, err = runWorkshop(t, "show", "absent"); err == nil {
		t.Error("show found an entry that does not exist")
	}
}

func TestWorkshop_FindReadsSavedScratchCopies(t *testing.T) {
	p := newExternalProject(t)
	root := p.store(t)
	draft := filepath.Join(root, ".wipnote", "scratch", "sess-1", "files", "plan.md")
	if err := os.MkdirAll(filepath.Dir(draft), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draft, []byte("intro\nretry backoff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := runWorkshop(t, "find", "backoff")
	if err != nil || !strings.Contains(out, draft+":2: retry backoff") {
		t.Fatalf("find: %v\n%s", err, out)
	}
	other := filepath.Join(p.base, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	extGit(t, other, "init", "-q")
	t.Chdir(other)
	if out, _, err = runWorkshop(t, "find", "backoff"); err != nil || strings.Contains(out, draft) {
		t.Errorf("find without --all reads another project's scratch copies: %v\n%s", err, out)
	}
	if out, _, err = runWorkshop(t, "find", "backoff", "--all"); err != nil || !strings.Contains(out, draft) || !strings.Contains(out, "("+p.code+")") {
		t.Errorf("find --all: %v\n%s", err, out)
	}
}

// Agents read this text, and a normal search stays in the project.
func TestWorkshop_HelpShowsNoAllExample(t *testing.T) {
	if long := workshopCmd().Long; strings.Contains(long, "--all") || strings.Contains(long, "all projects") {
		t.Errorf("the help suggests a search of every project:\n%s", long)
	}
}

func TestWorkshop_NewRefusals(t *testing.T) {
	p := newExternalProject(t)
	p.store(t)
	if _, _, err := runWorkshop(t, "new", "tool"); err == nil {
		t.Error("new accepted a missing purpose")
	}
	if _, _, err := runWorkshop(t, "new", "../tool", "--purpose", "x"); err == nil {
		t.Error("new accepted a name that climbs out")
	}
	out, _, err := runWorkshop(t, "new", "tool", "--purpose", "The first purpose")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runWorkshop(t, "new", "tool", "--purpose", "Again")
	if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(out)) || !strings.Contains(err.Error(), "The first purpose") {
		t.Errorf("taken name: %v, want the path and purpose of the first", err)
	}
	// A worktree is the same project, so the name is taken there too.
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", wt)
	t.Chdir(wt)
	if _, _, err = runWorkshop(t, "new", "tool", "--purpose", "Again"); err == nil {
		t.Error("a worktree got a workshop of its own")
	}
	if paths.IsStoreOwner(filepath.Dir(paths.WorkshopDir())) {
		t.Error("the app home became a project store")
	}
}
