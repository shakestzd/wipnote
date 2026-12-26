package worktree

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Only a file that something makes again may go without a word.
func TestPersonalIgnored(t *testing.T) {
	repo := newRepo(t)
	commitWork(t, repo, ".gitignore", "*\n")
	kept := []string{
		".env", "build/out.bin", "dist/app.js", "notes_node_modules",
		".wipnote/features/feat-1.html", ".wipnote/config.local.json", ".wipnote/scratch/draft.md",
		".wipnote/scratch/notes.log", // also a runtime pattern, but a person made it
		"sessions/mine.txt",          // a runtime name outside .wipnote
	}
	gone := []string{
		"node_modules/p/i.js", "web/node_modules/p/i.js", "a/__pycache__/m.pyc", ".pytest_cache/v", ".DS_Store",
		".wipnote/sessions/s/events.ndjson", ".wipnote/delegate/runs/r/brief.md", ".wipnote/wipnote.db", ".wipnote/logs/a",
	}
	for _, f := range slices.Concat(kept, gone) {
		put(t, filepath.Join(repo, filepath.FromSlash(f)))
	}
	got, err := personalIgnored(repo)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	slices.Sort(kept)
	if !slices.Equal(got, kept) {
		t.Errorf("got %q\nwant %q", got, kept)
	}
}

// On a disk that ignores case git matches Scratch/x.log to a runtime pattern.
func TestMadeByPersonIgnoresCase(t *testing.T) {
	for name, want := range map[string]bool{
		".wipnote/Scratch/x.log": true, ".WIPNOTE/scratch/x.log": true, ".wipnote/Config.local.json": true,
		".wipnote/logs/x.log": false, "Scratch/x.log": false,
	} {
		if got := madeByPerson(name); got != want {
			t.Errorf("madeByPerson(%q) = %v", name, got)
		}
	}
}

func TestRemoveIfDisposable_KeepsAnIgnoredFileWrittenLate(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	if r := RemoveIfDisposable(repo, p, "delegate/w", base, nil, nil); !r.Kept || !strings.Contains(r.Why, "conf/.env") {
		t.Fatalf("%+v", r)
	}
	clean, base := delegateWT(t, repo, "late")
	beforeRemoval = func() { put(t, filepath.Join(clean, ".env")) }
	t.Cleanup(func() { beforeRemoval = func() {} })
	if r := RemoveIfDisposable(repo, clean, "delegate/late", base, nil, nil); !r.Kept || !exists(filepath.Join(clean, ".env")) {
		t.Fatalf("%+v", r)
	}
}

// A session that nobody registered as a worker may still work in the folder.
func TestRemoveIfDisposable_KeepsAFolderThatAProgramWorksIn(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	workIn(t, p)
	if r := RemoveIfDisposable(repo, p, "delegate/w", base, nil, nil); !r.Kept || !strings.Contains(r.Why, "a program still has it") {
		t.Fatalf("%+v", r)
	}
	if !exists(p) {
		t.Error("the folder is not back in its place")
	}
}

// The reason can come up during the removal, so it is asked for at the end.
func TestRemoveIfDisposable_InUseBringsTheFolderBack(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	why := ""
	beforeRemoval = func() { why = "somebody started again" }
	t.Cleanup(func() { beforeRemoval = func() {} })
	inUse := func() string { return why }
	if r := RemoveIfDisposable(repo, p, "delegate/w", base, inUse, nil); !r.Kept || !r.BranchKept || r.Why != why || !exists(p) {
		t.Fatalf("%+v, folder there: %v", r, exists(p))
	}
}
