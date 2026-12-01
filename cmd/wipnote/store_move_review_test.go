package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// Regression tests for findings 4 to 12 of the PR 390 review
// (feat-b153fe64). Each test states the behaviour the review asked for.

func writeHook(t *testing.T, repo, name, marker string) {
	t.Helper()
	dir := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\ntouch '" + marker + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Finding 4: a failed untrack commit leaves no staged deletion behind.
func TestStoreMove_FailedUntrackLeavesIndexClean(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	// A signing program that always fails makes the commit fail after `git rm`.
	extGit(t, p.code, "config", "commit.gpgsign", "true")
	extGit(t, p.code, "config", "gpg.program", "false")
	out, err := runCLI(t, "store", "move", "--untrack")
	if err == nil {
		t.Fatalf("setup: the untrack commit did not fail:\n%s", out)
	}
	if staged := extGit(t, p.code, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("the failed untrack left staged changes:\n%s", staged)
	}
	if _, serr := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); serr != nil {
		t.Errorf("the failed untrack removed tracked files from the working tree: %v", serr)
	}
}

// Finding 5: the untrack commit runs no hook at all.
func TestStoreMove_UntrackCommitRunsNoHook(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	for _, h := range []string{"pre-commit", "commit-msg", "prepare-commit-msg", "post-commit"} {
		writeHook(t, p.code, h, filepath.Join(p.base, "ran-"+h))
	}
	if out, err := runCLI(t, "store", "move", "--untrack"); err != nil {
		t.Fatalf("store move --untrack: %v\n%s", err, out)
	}
	if got := extGit(t, p.code, "log", "-1", "--format=%s"); got != untrackStoreMessage {
		t.Fatalf("setup: no untrack commit was made, HEAD is %q", got)
	}
	for _, h := range []string{"pre-commit", "commit-msg", "prepare-commit-msg", "post-commit"} {
		if _, err := os.Stat(filepath.Join(p.base, "ran-"+h)); err == nil {
			t.Errorf("the untrack commit ran the %s hook", h)
		}
	}
}

// Finding 6: a .wipnote that is a symbolic link moves with its records.
func TestStoreMove_SymlinkedStoreKeepsItsRecords(t *testing.T) {
	p := newExternalProject(t)
	real := filepath.Join(p.base, "realstore")
	if err := os.MkdirAll(filepath.Join(real, "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "features", "feat-22222222.html"), []byte(featureRecord("feat-22222222", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "store", "move")
	root := paths.ShadowRootFor(p.code)
	if err != nil || !paths.IsMovedStore(root) {
		t.Fatalf("store move: %v\n%s", err, out)
	}
	if _, serr := os.Stat(filepath.Join(root, ".wipnote", "features", "feat-22222222.html")); serr != nil {
		t.Errorf("the store moved without its record: %v\n%s", serr, out)
	}
}

// Finding 7: a project with an in-repo store and an older app store keeps its
// in-repo store. Only a launcher says so, and no command repeats a refusal.
func TestAutoMoveStore_OlderAppStoreIsNamedOnlyByALauncher(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	if _, _, err := paths.CreateExternalStore(p.code, paths.OriginInit, nil); err != nil {
		t.Skipf("setup: cannot make an older app store beside an in-repo store: %v", err)
	}
	var command, launch bytes.Buffer
	autoMoveStore(&command, false)
	if command.Len() != 0 {
		t.Errorf("an ordinary command printed a notice:\n%s", command.String())
	}
	autoMoveStore(&launch, true)
	if !strings.Contains(launch.String(), "older app store") {
		t.Errorf("the launcher did not name the older app store:\n%s", launch.String())
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); err != nil {
		t.Errorf("the in-repo store did not stay: %v", err)
	}
}

// Finding 8: the busy check sees a cherry-pick sequence that stopped between
// picks, when CHERRY_PICK_HEAD is gone and the sequencer still has work.
func TestCheckoutBusy_BetweenCherryPicks(t *testing.T) {
	p := newExternalProject(t)
	p.write(t, "f.txt", "a\n")
	extGit(t, p.code, "add", "f.txt")
	extGit(t, p.code, "commit", "-q", "-m", "base")
	extGit(t, p.code, "checkout", "-q", "-b", "side")
	p.write(t, "f.txt", "b\n")
	extGit(t, p.code, "commit", "-q", "-am", "side one")
	p.write(t, "g.txt", "g\n")
	extGit(t, p.code, "add", "g.txt")
	extGit(t, p.code, "commit", "-q", "-m", "side two")
	p.write(t, "h.txt", "h\n")
	extGit(t, p.code, "add", "h.txt")
	extGit(t, p.code, "commit", "-q", "-m", "side three")
	extGit(t, p.code, "checkout", "-q", "main")
	p.write(t, "f.txt", "c\n")
	extGit(t, p.code, "commit", "-q", "-am", "main edit")
	// The first pick conflicts. The user resolves it with a plain commit.
	_, _ = gitRunner(p.code, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "cherry-pick", "side~2", "side~1", "side")
	p.write(t, "f.txt", "b\n")
	extGit(t, p.code, "add", "f.txt")
	extGit(t, p.code, "commit", "-q", "--no-edit")
	if _, err := os.Stat(filepath.Join(p.code, ".git", "sequencer")); err != nil {
		t.Fatalf("setup: no sequencer state: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.code, ".git", "CHERRY_PICK_HEAD")); err == nil {
		t.Fatal("setup: CHERRY_PICK_HEAD is still there")
	}
	if got := checkoutBusy(p.code); got == "" {
		t.Error("checkoutBusy says the checkout is free in the middle of a cherry-pick sequence")
	}
}

// Finding 9: a launcher told to use another project (WIPNOTE_PROJECT_DIR) does
// not remove the store of the folder it happens to run in.
func TestAutoMoveStore_HonoursProjectDirOverride(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	other := filepath.Join(p.base, "other")
	if err := os.MkdirAll(filepath.Join(other, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	head := extGit(t, p.code, "rev-parse", "HEAD")
	t.Setenv("WIPNOTE_PROJECT_DIR", other)
	var out bytes.Buffer
	autoMoveStore(&out, true) // what main.go runs for a launcher, with no check of the override
	if now := extGit(t, p.code, "rev-parse", "HEAD"); now != head {
		t.Errorf("the launcher committed in the working directory's project: %s", extGit(t, p.code, "log", "-1", "--format=%s"))
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Errorf("the launcher deleted the working directory's store: %v", err)
	}
}

// Finding 10: a launch from a linked worktree untracks the store in that
// worktree only. It makes no commit on the main checkout's branch.
func TestAutoMoveStore_WorktreeLaunchLeavesMainBranchAlone(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "wt", wt)
	head := extGit(t, p.code, "rev-parse", "main")
	t.Chdir(wt)
	var out bytes.Buffer
	autoMoveStore(&out, true)
	if now := extGit(t, p.code, "rev-parse", "main"); now != head {
		t.Errorf("the launch from the worktree committed on main: %s\n%s", extGit(t, p.code, "log", "-1", "--format=%s", "main"), out.String())
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); err != nil {
		t.Errorf("the main checkout's folder did not stay: %v", err)
	}
	if got := extGit(t, wt, "log", "-1", "--format=%s"); got != untrackStoreMessage {
		t.Errorf("the worktree's branch has no untrack commit, HEAD is %q", got)
	}
	// A later launch in the main checkout removes its folder.
	t.Chdir(p.code)
	autoMoveStore(&out, true)
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Errorf("the launch in the main checkout left its folder:\n%s", out.String())
	}
}

// Finding 11: on a case-insensitive file system two spellings of one folder
// share one moved store.
func TestAutoMoveStore_CaseSpellingsShareOneStore(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	upper := filepath.Join(p.parent, "CODE")
	if _, err := os.Stat(upper); err != nil {
		t.Skip("the file system is case-sensitive")
	}
	var out bytes.Buffer
	autoMoveStore(&out, false)
	t.Chdir(upper)
	autoMoveStore(&out, false)
	entries, err := os.ReadDir(filepath.Dir(paths.ShadowRootFor(p.code)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 1 {
		t.Errorf("one folder has %d app stores: %v\n%s", len(names), names, out.String())
	}
	if a, b := paths.StoreOwnerFor(p.code), paths.StoreOwnerFor(upper); a != b {
		t.Errorf("the two spellings resolve to different stores: %s and %s", a, b)
	}
}

// Finding 12: no error tells the user to run the removed `wipnote init --in-repo`.
func TestNoErrorNamesTheRemovedInitFlag(t *testing.T) {
	if msg := errContainerExternalStore.Error(); strings.Contains(msg, "init --in-repo") {
		t.Errorf("an error still names the removed flag: %s", msg)
	}
	if out, err := runCLI(t, "init", "--in-repo"); err == nil {
		t.Errorf("setup: `wipnote init --in-repo` still exists:\n%s", out)
	}
}

// The dry run names the checkout the real run would change: the linked
// worktree it runs in, not the main checkout.
func TestStoreMove_DryRunNamesTheCheckoutItWouldChange(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "wt", wt)
	t.Chdir(wt)
	out, err := runCLI(t, "store", "move", "--untrack", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if want := "in " + wt + " and delete " + filepath.Join(wt, ".wipnote"); !strings.Contains(out, want) {
		t.Errorf("the dry run does not name the worktree:\n%s", out)
	}
	if strings.Contains(out, "delete "+filepath.Join(p.code, ".wipnote")) {
		t.Errorf("the dry run names the main checkout, which the run leaves alone:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(wt, ".wipnote", "config.json")); err != nil {
		t.Errorf("the dry run changed the worktree: %v", err)
	}
}
