package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPRTidyGroupsInterleavedItems(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a\n\nFirst body line.\n\nCo-Authored-By: Ann <ann@example.com>\nClaude-Session: s-1", map[string]string{"a.go": "a\n"})
	r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
	r.commit("extend a\n\nRefs: feat-aaaaaaaa\nCo-Authored-By: Ann <ann@example.com>\nCo-Authored-By: Bo <bo@example.com>", map[string]string{"a2.go": "a2\n"})
	treeBefore := r.headTree()

	var out strings.Builder
	res, err := runPRTidy(r.dir, "main", prTidyOptions{}, &out)
	if err != nil {
		t.Fatalf("tidy: %v\n%s", err, out.String())
	}
	if got := r.subjects(); len(got) != 2 || got[0] != "feat-aaaaaaaa: add a" || got[1] != "feat-bbbbbbbb: add b" {
		t.Fatalf("subjects after tidy = %q", got)
	}
	if r.headTree() != treeBefore {
		t.Fatal("tidy changed the tree")
	}
	if !strings.HasPrefix(res.BackupRef, "refs/wipnote/backup/feature/") {
		t.Fatalf("BackupRef = %q", res.BackupRef)
	}
	if !strings.Contains(out.String(), res.BackupRef) || !strings.Contains(out.String(), "git reset --hard "+res.BackupRef) {
		t.Fatalf("output must print the backup ref and the restore command:\n%s", out.String())
	}
	r.git("rev-parse", "--verify", res.BackupRef)

	msg := r.git("log", "-1", "--format=%B", "HEAD~1")
	for _, want := range []string{"First body line.", "- extend a", "Claude-Session: s-1", "Co-Authored-By: Bo <bo@example.com>"} {
		if !strings.Contains(msg, want) {
			t.Errorf("group message lacks %q:\n%s", want, msg)
		}
	}
	if n := strings.Count(msg, "Refs: feat-aaaaaaaa"); n != 1 {
		t.Errorf("want one Refs trailer, got %d:\n%s", n, msg)
	}
	if n := strings.Count(msg, "Co-Authored-By: Ann <ann@example.com>"); n != 1 {
		t.Errorf("want Ann once, got %d:\n%s", n, msg)
	}
	if date := r.git("log", "-1", "--format=%aI", "HEAD~1"); date != "2026-01-01T10:02:00Z" {
		t.Errorf("group author date = %q, want the first commit's", date)
	}
}

func TestPRTidyFoldsFixupsIntoTheirTarget(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
	r.commit("fixup! feat-aaaaaaaa: add a", map[string]string{"a.go": "a fixed\n"})
	treeBefore := r.headTree()
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if got := r.subjects(); len(got) != 2 || got[0] != "feat-aaaaaaaa: add a" {
		t.Fatalf("subjects after tidy = %q", got)
	}
	if msg := r.git("log", "-1", "--format=%B", "HEAD~1"); strings.Contains(msg, "fixup!") {
		t.Fatalf("a fixup subject must not reach the message:\n%s", msg)
	}
	if r.headTree() != treeBefore {
		t.Fatal("tidy changed the tree")
	}
}

func TestPRTidyLeavesUnattributedCommitsInPlace(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("tweak docs", map[string]string{"doc.md": "d\n"})
	r.commit("feat-aaaaaaaa: extend a", map[string]string{"a.go": "a2\n"})
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if got := r.subjects(); len(got) != 2 || got[0] != "feat-aaaaaaaa: add a" || got[1] != "tweak docs" {
		t.Fatalf("subjects after tidy = %q", got)
	}
}

func TestPRTidyDryRunChangesNothing(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-aaaaaaaa: extend a", map[string]string{"a.go": "a2\n"})
	head := r.head()
	var out strings.Builder
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{DryRun: true}, &out); err != nil {
		t.Fatal(err)
	}
	if r.head() != head {
		t.Fatal("dry run moved HEAD")
	}
	if refs := r.git("for-each-ref", "refs/wipnote/backup/"); refs != "" {
		t.Fatalf("dry run wrote a backup ref: %s", refs)
	}
	if !strings.Contains(out.String(), "extend a") || !strings.Contains(out.String(), prItemA) {
		t.Fatalf("dry run must print the plan:\n%s", out.String())
	}
}

func TestPRTidyRefusesUnsafeStates(t *testing.T) {
	cases := map[string]func(r *prTestRepo){
		"dirty tree": func(r *prTestRepo) { r.write(map[string]string{"a.go": "dirty\n"}) },
		"detached HEAD": func(r *prTestRepo) {
			r.git("checkout", "-q", "--detach")
		},
		"merge commit": func(r *prTestRepo) {
			r.git("checkout", "-q", "-b", "side", "main")
			r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
			r.git("checkout", "-q", "feature")
			r.git("merge", "-q", "--no-ff", "--no-edit", "side")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newPRTestRepo(t)
			r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
			r.commit("feat-aaaaaaaa: extend a", map[string]string{"a2.go": "a2\n"})
			setup(r)
			head := r.head()
			if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err == nil {
				t.Fatalf("tidy must refuse a %s", name)
			}
			if r.head() != head {
				t.Fatal("a refused tidy moved HEAD")
			}
		})
	}
}

func TestPRTidyRefusesPushedCommitsUnlessAllowed(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-aaaaaaaa: extend a", map[string]string{"a2.go": "a2\n"})
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("init bare: %v %s", err, out)
	}
	r.git("remote", "add", "origin", remote)
	r.git("push", "-q", "-u", "origin", "feature")
	head := r.head()

	_, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "--allow-pushed") {
		t.Fatalf("want a refusal naming --allow-pushed, got %v", err)
	}
	if r.head() != head {
		t.Fatal("a refused tidy moved HEAD")
	}

	var out strings.Builder
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{AllowPushed: true}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "--force-with-lease") {
		t.Fatalf("want a --force-with-lease notice:\n%s", out.String())
	}
	if got := r.subjects(); len(got) != 1 {
		t.Fatalf("subjects after tidy = %q", got)
	}
	if remoteHead := r.git("rev-parse", "origin/feature"); remoteHead != head {
		t.Fatal("tidy must never push")
	}
}

func TestPRTidyRestoresBranchOnConflict(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: write f", map[string]string{"f.txt": "one\n"})
	r.commit("feat-bbbbbbbb: change f", map[string]string{"f.txt": "two\n"})
	r.commit("feat-aaaaaaaa: change f again", map[string]string{"f.txt": "three\n"})
	head := r.head()

	_, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{})
	if err == nil {
		t.Fatal("want an error when the reorder conflicts")
	}
	if !strings.Contains(err.Error(), "change f again") {
		t.Fatalf("error must name the commit that collided: %v", err)
	}
	if r.head() != head {
		t.Fatalf("HEAD = %s, want the branch restored to %s", r.head(), head)
	}
	if status := r.git("status", "--porcelain"); status != "" {
		t.Fatalf("work tree not clean after restore: %s", status)
	}
	gitDir := r.git("rev-parse", "--absolute-git-dir")
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(gitDir, d)); err == nil {
			t.Fatalf("a %s directory is left behind", d)
		}
	}
}

func TestPRTidyNothingToDo(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
	head := r.head()
	res, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rewritten || r.head() != head {
		t.Fatal("a branch already at one commit per item must not be rewritten")
	}
}
