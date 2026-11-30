package worktree_test

// Tests for re-review finding 9 on feat-7e33d2ab: StartRef picks the remote
// in the order origin, the single remote, the default branch's configured
// remote, and never assumes the remote is called origin.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/worktree"
)

// cloneAs clones a fresh upstream repo with its remote named name.
func cloneAs(t *testing.T, name string) (clone, upstream string) {
	t.Helper()
	upstream = setupGitRepo(t)
	gitOut(t, upstream, "branch", "-M", "main")
	clone = filepath.Join(t.TempDir(), "clone")
	gitOut(t, filepath.Dir(clone), "clone", "-q", "-o", name, upstream, clone)
	return clone, upstream
}

func TestStartRef_SingleRemoteNotNamedOrigin(t *testing.T) {
	clone, _ := cloneAs(t, "upstream")
	got, err := worktree.StartRef(clone)
	if err != nil {
		t.Fatalf("StartRef with one remote named upstream: %v", err)
	}
	if got != "upstream/main" {
		t.Errorf("StartRef = %q, want upstream/main", got)
	}
}

func TestStartRef_DefaultBranchConfiguredRemote(t *testing.T) {
	clone, upstream := cloneAs(t, "fork")
	gitOut(t, clone, "remote", "add", "mirror", upstream)
	gitOut(t, clone, "fetch", "-q", "mirror")
	// The clone set branch.main.remote=fork; with two remotes and no origin,
	// that setting decides.
	got, err := worktree.StartRef(clone)
	if err != nil {
		t.Fatalf("StartRef with two remotes and branch.main.remote=fork: %v", err)
	}
	if got != "fork/main" {
		t.Errorf("StartRef = %q, want fork/main", got)
	}
}

func TestStartRef_ChosenRemoteWithoutTrackingRefNamesFetch(t *testing.T) {
	dir := setupGitRepo(t)
	gitOut(t, dir, "branch", "-M", "main")
	gitOut(t, dir, "remote", "add", "upstream", filepath.Join(t.TempDir(), "absent.git"))
	_, err := worktree.StartRef(dir)
	if err == nil {
		t.Fatal("want an error when the only remote has no tracking ref")
	}
	if !strings.Contains(err.Error(), "git fetch upstream") {
		t.Errorf("error does not name `git fetch upstream`: %v", err)
	}
}

func TestStartRef_OriginWinsOverOtherRemotes(t *testing.T) {
	clone, upstream := cloneAs(t, "origin")
	gitOut(t, clone, "remote", "add", "zzz", upstream)
	gitOut(t, clone, "fetch", "-q", "zzz")
	got, err := worktree.StartRef(clone)
	if err != nil {
		t.Fatalf("StartRef: %v", err)
	}
	if got != "origin/main" {
		t.Errorf("StartRef = %q, want origin/main", got)
	}
}
