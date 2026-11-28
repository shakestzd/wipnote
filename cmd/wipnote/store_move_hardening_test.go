package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

// Regression tests for the suspicions of the PR 390 review that a probe
// reproduced on the branch (feat-b153fe64). Each test failed before its fix.

// a project git call that hangs does not hang the command for ever.
func TestAutoMoveStore_SlowProjectGitCallIsCutShort(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	slow := filepath.Join(p.base, "slow-gpg")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 30\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	extGit(t, p.code, "config", "commit.gpgsign", "true")
	extGit(t, p.code, "config", "gpg.program", slow)
	old := storeMoveGitLimit
	storeMoveGitLimit = 2 * time.Second
	t.Cleanup(func() { storeMoveGitLimit = old })
	done := make(chan string, 1)
	go func() {
		var out bytes.Buffer
		autoMoveStore(&out, true)
		done <- out.String()
	}()
	select {
	case out := <-done:
		if !strings.Contains(out, "did not finish within") {
			t.Errorf("the launch does not say that git ran out of time:\n%s", out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the launch was still waiting on git after 20 seconds")
	}
	if staged := extGit(t, p.code, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("the cut-short untrack left staged changes:\n%s", staged)
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); err != nil {
		t.Errorf("the cut-short untrack removed tracked files: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.code, ".git", "index.lock")); err == nil {
		t.Error("the cut-short git call left index.lock behind")
	}
}

// a temp copy left by a killed move is removed by a later move.
func TestAutoMoveStore_SweepsAStaleTempCopy(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	root := paths.ShadowRootFor(p.code)
	left := filepath.Join(filepath.Dir(root), ".tmp-"+filepath.Base(root)+"-123456")
	if err := os.MkdirAll(filepath.Join(left, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	young := filepath.Join(filepath.Dir(root), ".tmp-another-project-654321")
	if err := os.MkdirAll(young, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(left, stale, stale); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	autoMoveStore(&out, true)
	if _, err := os.Stat(left); err == nil {
		t.Errorf("the stale temp copy %s is still there after a move", filepath.Base(left))
	}
	if _, err := os.Stat(young); err != nil {
		t.Errorf("the move removed a temp copy that another run may still be filling: %v", err)
	}
}

// a moved_from value that points outside the project deletes nothing there.
func TestAutoMoveStore_MovedFromCannotLeaveTheProject(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	var out bytes.Buffer
	autoMoveStore(&out, false)
	root := paths.ShadowRootFor(p.code)
	victim := filepath.Join(p.parent, "victim")
	if err := os.MkdirAll(victim, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(victim, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pf := filepath.Join(root, paths.ProjectFileName)
	body := mustRead(t, pf)
	if !strings.Contains(body, `"moved_from": ".wipnote"`) {
		t.Fatalf("setup: unexpected project file:\n%s", body)
	}
	if err := os.WriteFile(pf, []byte(strings.Replace(body, `"moved_from": ".wipnote"`, `"moved_from": "../victim"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	autoMoveStore(&out, true)
	if _, err := os.Stat(filepath.Join(victim, "keep.txt")); err != nil {
		t.Errorf("a launch deleted a folder outside the project: %v\n%s", err, out.String())
	}
	if cliOut, err := runCLI(t, "store", "move", "--untrack"); err == nil || !strings.Contains(err.Error()+cliOut, "moved_from") {
		t.Errorf("`store move --untrack` does not refuse the value: %v\n%s", err, cliOut)
	}
	if _, err := os.Stat(filepath.Join(victim, "keep.txt")); err != nil {
		t.Errorf("`store move --untrack` deleted a folder outside the project: %v", err)
	}
}

// a sparse checkout that leaves the store out does not fail on every launch.
func TestAutoMoveStore_SparseCheckoutIsSkippedQuietly(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	var out bytes.Buffer
	autoMoveStore(&out, false)
	if err := os.MkdirAll(filepath.Join(p.code, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.write(t, "src/a.go", "package src\n")
	extGit(t, p.code, "add", "src/a.go")
	extGit(t, p.code, "commit", "-q", "-m", "src")
	extGit(t, p.code, "sparse-checkout", "set", "--cone", "src")
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); err == nil {
		t.Skip("setup: the sparse checkout kept the store folder")
	}
	var first, second bytes.Buffer
	autoMoveStore(&first, true)
	autoMoveStore(&second, true)
	t.Logf("first launch:\n%s\nsecond launch:\n%s", first.String(), second.String())
	if strings.Contains(second.String(), "untrack") {
		t.Errorf("the second launch still fails to untrack the store")
	}
	if status := extGit(t, p.code, "status", "--porcelain"); status != "" {
		t.Errorf("the launches left the project's tree or index changed:\n%s", status)
	}
	if cliOut, err := runCLI(t, "store", "move", "--untrack"); err == nil || !strings.Contains(err.Error()+cliOut, "sparse") {
		t.Errorf("`store move --untrack` does not name the sparse checkout: %v\n%s", err, cliOut)
	}
}

// a .wipnote that is a plain file is not moved as an empty store.
func TestAutoMoveStore_PlainFileIsNotMovedAsAStore(t *testing.T) {
	p := newExternalProject(t)
	p.write(t, ".wipnote", "not a folder\n")
	var out bytes.Buffer
	autoMoveStore(&out, true)
	if paths.IsMovedStore(paths.ShadowRootFor(p.code)) {
		t.Errorf("a plain file named .wipnote moved as a store:\n%s", out.String())
	}
	if got := mustRead(t, filepath.Join(p.code, ".wipnote")); got != "not a folder\n" {
		t.Errorf("the plain file changed: %q", got)
	}
}

// a store commit queued by a linked worktree is dropped by the move too.
func TestStoreMove_WorktreeQueuedIntentIsDropped(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "wt", wt)
	rel := ".wipnote/features/feat-11111111.html"
	if err := os.WriteFile(filepath.Join(wt, rel), []byte(featureRecord("feat-11111111", " data-status=\"wt\"")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := appendCommitIntent(wt, []string{rel}, "wipnote: worktree edit", "feat-11111111", "update"); err != nil {
		t.Fatal(err)
	}
	head := extGit(t, wt, "rev-parse", "HEAD")
	t.Chdir(wt)
	if out, err := runCLI(t, "status"); err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if now := extGit(t, wt, "rev-parse", "HEAD"); now != head {
		t.Errorf("an ordinary command committed in the worktree: %s", extGit(t, wt, "log", "-1", "--format=%s"))
	}
	ob, err := openCommitOutbox(wt)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := ob.Pending()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range pending {
		if len(i.RelPaths) > 0 && strings.HasPrefix(i.RelPaths[0], ".wipnote/") {
			t.Errorf("a store commit is still queued after the move: %+v", i)
		}
	}
}
