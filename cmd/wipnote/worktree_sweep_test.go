package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/worktree"
)

// sweepCmdRepo is a repo with a merged branch, an unmerged one and one whose
// item is in progress. It becomes the working directory.
func sweepCmdRepo(t *testing.T) func(args ...string) string {
	t.Helper()
	// The user's git config, such as commit signing, must not reach this repo.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.email=t@example.com",
			"-c", "user.name=t"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "one")
	git("branch", "done")
	git("branch", "feature/feat-aaaaaaa1")
	git("checkout", "-q", "-b", "later")
	// An empty commit would leave main's tree unchanged and count as merged.
	writeGuardFile(t, filepath.Join(root, "work.txt"), "w")
	git("add", "work.txt")
	git("commit", "-q", "-m", "unmerged")
	git("checkout", "-q", "main")
	git("commit", "-q", "--allow-empty", "-m", "two")
	writeGuardFile(t, filepath.Join(root, ".wipnote", "features", "feat-aaaaaaa1.html"),
		`<article id="feat-aaaaaaa1" data-type="feature" data-status="in-progress"></article>`)
	writeGuardFile(t, filepath.Join(root, ".git", "info", "exclude"), ".wipnote/\n")
	t.Chdir(root)
	old := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = old })
	return git
}

// The command is a dry run until --yes, passes the item guard through, and
// prints why each branch is kept.
func TestWorktreeSweepCmd(t *testing.T) {
	git := sweepCmdRepo(t)

	run := func(args ...string) string {
		t.Helper()
		out := &bytes.Buffer{}
		cmd := worktreeCmd()
		cmd.SetOut(out)
		cmd.SetArgs(append([]string{"sweep"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	before := git("for-each-ref")
	dry := run()
	if after := git("for-each-ref"); after != before {
		t.Errorf("dry run changed refs:\n%s", after)
	}
	for _, want := range []string{
		"Would delete: done - merged",
		"Kept: feature/feat-aaaaaaa1 - feat-aaaaaaa1 is in progress",
		"Kept: later - not merged",
		"Kept: main - default branch",
		"Dry run. Re-run with --yes to delete.",
	} {
		if !strings.Contains(dry, want) {
			t.Errorf("dry run lacks %q:\n%s", want, dry)
		}
	}

	applied := run("--yes")
	if !strings.Contains(applied, "Deleted: done - merged") {
		t.Errorf("apply output:\n%s", applied)
	}
	// Sorted here, because the user's branch.sort can change git's order.
	left := strings.Fields(git("branch", "--format=%(refname:short)"))
	slices.Sort(left)
	if want := []string{"feature/feat-aaaaaaa1", "later", "main"}; !slices.Equal(left, want) {
		t.Errorf("branches left = %q, want %q", left, want)
	}
}

// A deleted tip that was saved is printed with the ref that restores it.
func TestPrintSweepReport_ShowsArchiveRef(t *testing.T) {
	out := &bytes.Buffer{}
	printSweepReport(out, []worktree.SweptBranch{{Name: "s", Merged: worktree.MergedPatch,
		Delete: true, Archive: "refs/wipnote-archive/s/abc"}}, true)
	want := "Deleted: s - merged (patch)\n  Tip saved at refs/wipnote-archive/s/abc\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}
