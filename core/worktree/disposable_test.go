package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Only a file with evidence that a tool makes it again may go without a word.
// A name alone proves nothing, and records under .wipnote are no exception.
func TestPersonalIgnored(t *testing.T) {
	repo := newRepo(t)
	for _, f := range []string{"package.json", "web/package.json"} {
		commitWork(t, repo, f, "{}\n")
	}
	commitWork(t, repo, ".gitignore", "*\n")
	kept := []string{
		".env", "build/out.bin", "notes_node_modules", ".DS_Store", ".pytest_cache/v",
		"lib/node_modules/p/i.js",                         // no package.json beside it
		"loose/package.json", "loose/node_modules/p/i.js", // nobody tracks that package.json
		"a/__pycache__/notes.txt", "a/m.pyc",
		".wipnote/features/feat-1.html", ".wipnote/config.local.json", ".wipnote/scratch/notes.log",
		".wipnote/sessions/s/events.ndjson", ".wipnote/delegate/runs/r/brief.md", ".wipnote/wipnote.db", ".wipnote/logs/a",
	}
	gone := []string{"node_modules/p/i.js", "web/node_modules/@s/p/i.js", "a/__pycache__/m.cpython-312.pyc"}
	for _, f := range slices.Concat(kept, gone) {
		put(t, filepath.Join(repo, filepath.FromSlash(f)))
	}
	policy := filepath.Join(repo, ".wipnote", ".gitignore")
	writeFile(t, policy, wipnoteGitignoreContent)
	got, err := personalIgnored(repo)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	slices.Sort(kept)
	if !slices.Equal(got, kept) {
		t.Errorf("got %q\nwant %q", got, kept)
	}
	writeFile(t, policy, wipnoteGitignoreContent+"mine\n")
	if got, err := personalIgnored(repo); err != nil || !slices.Contains(got, ".wipnote/.gitignore") {
		t.Errorf("an edited policy file is not named: %q, %v", got, err)
	}
}

// Installing again makes neither a link that a person set nor a clone with its
// own commits.
func TestPersonalIgnored_NodeModulesLinkOrClone(t *testing.T) {
	repo := newRepo(t)
	commitWork(t, repo, "package.json", "{}\n")
	commitWork(t, repo, "web/package.json", "{}\n")
	commitWork(t, repo, ".gitignore", "node_modules\n")
	if err := os.Symlink(t.TempDir(), filepath.Join(repo, "node_modules")); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(repo, "web", "node_modules", "p")
	put(t, filepath.Join(clone, "i.js"))
	gitRun(t, clone, "init", "-q")
	got, err := personalIgnored(repo)
	slices.Sort(got)
	if want := []string{"node_modules", "web/node_modules/p/"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v; want %q", got, err, want)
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
