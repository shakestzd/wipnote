package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
)

// relinkProject is a repo with an app store, one feature and three commits on
// a branch, each linked to the feature by hash.
func relinkProject(t *testing.T) (p externalProject, storeDir, feat string) {
	t.Helper()
	p = newExternalProject(t)
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_COMMITTER_NAME": "t",
		"GIT_AUTHOR_EMAIL": "t@example.invalid", "GIT_COMMITTER_EMAIL": "t@example.invalid"} {
		t.Setenv(k, v)
	}
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	root := paths.ExternalStoreFor(p.code)
	storeDir = root + "/.wipnote"
	feat = newStoreFeature(t, root, "relink me")
	extGit(t, p.code, "checkout", "-q", "-b", "work")
	for i, subject := range []string{"add the parser", "wip", "tidy the parser"} {
		t.Setenv("GIT_AUTHOR_DATE", []string{"2026-01-02T03:04:05+00:00", "2026-01-02T03:05:05+00:00", "2026-01-02T03:06:05+00:00"}[i])
		p.write(t, "f"+string(rune('a'+i))+".go", "package main\n")
		extGit(t, p.code, "add", "-A")
		extGit(t, p.code, "commit", "-q", "-m", subject)
		if err := runLinkCommit("feature", feat, extGit(t, p.code, "rev-parse", "HEAD")); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_AUTHOR_DATE", "")
	return p, storeDir, feat
}

func commitEdges(t *testing.T, storeDir, id string) map[string]string {
	t.Helper()
	node, err := htmlparse.ParseFile(workitem.NodePath(storeDir, id))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range node.Edges[string(RelCommittedIn)] {
		out[e.TargetID] = e.Properties[replacesProp]
	}
	return out
}

// rewriteBranch gives every commit on the branch a new hash, the way a rebase
// onto a moved main does, and drops the old objects.
func rewriteBranch(t *testing.T, p externalProject, squashLast bool) {
	t.Helper()
	extGit(t, p.code, "checkout", "-q", "main")
	p.write(t, "main2.go", "package main\n")
	extGit(t, p.code, "add", "-A")
	extGit(t, p.code, "commit", "-q", "-m", "main moves on")
	extGit(t, p.code, "checkout", "-q", "work")
	extGit(t, p.code, "rebase", "-q", "main")
	if squashLast {
		extGit(t, p.code, "reset", "-q", "--soft", "HEAD~2")
		extGit(t, p.code, "commit", "-q", "-m", "parser cleanup, squashed")
	}
	extGit(t, p.code, "reflog", "expire", "--expire=now", "--all")
	extGit(t, p.code, "gc", "-q", "--prune=now")
}

func TestRelinkCommits_FollowsARebase(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	before := commitEdges(t, storeDir, feat)
	rewriteBranch(t, p, false)

	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, true); err != nil {
		t.Fatal(err)
	}
	if len(commitEdges(t, storeDir, feat)) != 3 || !strings.Contains(out.String(), "Would repair 3") {
		t.Fatalf("the dry run changed something or found too little:\n%s", out.String())
	}
	for old := range commitEdges(t, storeDir, feat) {
		if _, kept := before[old]; !kept {
			t.Fatal("the dry run rewrote an edge")
		}
	}

	out.Reset()
	if err := runRelinkCommits(&out, "", false); err != nil {
		t.Fatal(err)
	}
	after := commitEdges(t, storeDir, feat)
	if len(after) != 3 {
		t.Fatalf("edges after relink = %d, want 3:\n%s", len(after), out.String())
	}
	live := strings.Fields(extGit(t, p.code, "log", "--format=%H", "main..work"))
	for _, h := range live {
		old, ok := after[h]
		if _, wasLinked := before[old]; !ok || !wasLinked {
			t.Errorf("commit %s is not linked, or names no replaced hash (%q):\n%s", h[:8], old, out.String())
		}
	}
	// A second run finds nothing to do.
	out.Reset()
	if err := runRelinkCommits(&out, feat, false); err != nil || !strings.Contains(out.String(), "Repaired 0 commit link(s). 0 link(s)") {
		t.Errorf("second run: %v\n%s", err, out.String())
	}
}

// A squash folds two commits into one with a new subject. Their links have no
// match, so they are kept and reported; the surviving commit is repaired.
func TestRelinkCommits_KeepsLinksASquashOrphaned(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	rewriteBranch(t, p, true)
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Repaired 1 commit link(s). 2 link(s)") {
		t.Fatalf("summary:\n%s", out.String())
	}
	if got := len(commitEdges(t, storeDir, feat)); got != 3 {
		t.Errorf("edges = %d, want 3: an unmatched link must stay", got)
	}
}

// Two recorded hashes of one commit (it was amended, then rebased) end as one
// link, never two.
func TestRelinkCommits_TwoOldHashesBecomeOneLink(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	t.Setenv("GIT_COMMITTER_NAME", "other") // a new committer gives the same commit a second hash
	extGit(t, p.code, "commit", "-q", "--amend", "--no-edit")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	mid := extGit(t, p.code, "rev-parse", "HEAD")
	if err := runLinkCommit("feature", feat, mid); err != nil {
		t.Fatal(err)
	}
	rewriteBranch(t, p, false)
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	edges := commitEdges(t, storeDir, feat)
	if strings.Count(out.String(), "relink:") != 4 || len(edges) != 3 {
		t.Fatalf("edges = %d, want 4 repairs and 3 edges (one per live commit):\n%s", len(edges), out.String())
	}
	for h := range edges {
		if extGit(t, p.code, "cat-file", "-t", h) != "commit" {
			t.Errorf("edge %s points at no commit", h[:8])
		}
	}
}
