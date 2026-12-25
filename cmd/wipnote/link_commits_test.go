package main

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
)

// TestSharedRepo_GitHoldsNoIDAndTheStoreFollowsGit walks an item from start to
// a squash merge in a repo with an app-owned store: git never holds the id, and
// the item always leads to the commits that hold its work.
// wipnote:size-ok: one item's life in order; each step needs the state before it.
func TestSharedRepo_GitHoldsNoIDAndTheStoreFollowsGit(t *testing.T) {
	p := newExternalProject(t)
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	owner, err := ensureExternalStore(p.code, paths.OriginInit)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(owner, ".wipnote")
	track := testSetupTrack(t, dir)
	id := createItem(t, dir, "feature", "Add login page", track)
	if err := runWiSetStatus("feature", id, "in-progress"); err != nil {
		t.Fatal(err)
	}
	b := gitlink.ForItem(owner, id)
	if len(b) != 1 || b[0].Name != "feature/add-login-page" {
		t.Fatalf("recorded branches = %+v, want feature/add-login-page", b)
	}
	wt := provGit(t, p.code, "worktree", "list", "--porcelain")
	wt = strings.TrimPrefix(strings.Split(wt[strings.LastIndex(wt, "worktree "):], "\n")[0], "worktree ")
	writeSourceFile(t, wt, "login.go")
	provGit(t, wt, "add", "login.go")
	provGit(t, wt, "commit", "-q", "-m", "add login page")
	sha := provGit(t, wt, "rev-parse", "HEAD")

	refresh := func() []string {
		t.Helper()
		if err := refreshCommitLinks(&bytes.Buffer{}, dir, ""); err != nil {
			t.Fatal(err)
		}
		node, err := htmlparse.ParseFile(workitem.NodePath(dir, id))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range node.Edges[string(RelCommittedIn)] {
			got = append(got, e.TargetID)
		}
		return got
	}
	if got := refresh(); len(got) != 1 || got[0] != sha {
		t.Fatalf("links = %v, want the branch commit %s", got, sha)
	}

	// A link another branch or a person made stays, whatever happens to its commit.
	provGit(t, p.code, "checkout", "-q", "-b", "aside")
	t.Setenv("GIT_AUTHOR_DATE", "2001-01-01T00:00:00Z")
	provGit(t, p.code, "commit", "-q", "--allow-empty", "-m", "by hand")
	t.Setenv("GIT_AUTHOR_DATE", "")
	byHand := provGit(t, p.code, "rev-parse", "HEAD")
	if err := runLinkCommit("feature", id, byHand); err != nil {
		t.Fatal(err)
	}
	provGit(t, p.code, "checkout", "-q", "main")
	provGit(t, p.code, "branch", "-D", "aside")

	provGit(t, p.code, "merge", "-q", "--squash", b[0].Name)
	provGit(t, p.code, "commit", "-q", "-m", "Add login page (#7)")
	squash := provGit(t, p.code, "rev-parse", "HEAD")
	if got := refresh(); len(got) != 3 {
		t.Fatalf("links while the branch still exists = %v, want all three commits", got)
	}
	provGit(t, p.code, "worktree", "remove", "--force", wt)
	provGit(t, p.code, "branch", "-D", b[0].Name)
	if got := refresh(); len(got) != 2 || !slices.Contains(got, squash) || !slices.Contains(got, byHand) {
		t.Fatalf("links after the squash merge = %v, want %s and %s", got, squash, byHand)
	}
	history := provGit(t, p.code, "log", "--all", "-p", "--format=%B") + provGit(t, p.code, "for-each-ref")
	if strings.Contains(history, id) || strings.Contains(history, track) {
		t.Errorf("git holds a work item id:\n%s", history)
	}
}
