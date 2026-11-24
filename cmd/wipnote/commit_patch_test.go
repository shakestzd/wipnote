package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/workitem"
)

// commitPatchIDs maps each committed_in edge's hash to its recorded patch id.
func commitPatchIDs(t *testing.T, storeDir, id string) map[string]string {
	t.Helper()
	node, err := htmlparse.ParseFile(workitem.NodePath(storeDir, id))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range node.Edges[string(RelCommittedIn)] {
		out[e.TargetID] = e.Properties[patchIDProp]
	}
	return out
}

// rebaseKeepingOldObjects rewrites the branch the way a rebase onto a moved
// main does, and leaves the old commits in the object store, as git does
// until a gc prunes them (feat-cef12cf2).
func rebaseKeepingOldObjects(t *testing.T, p externalProject) {
	t.Helper()
	extGit(t, p.code, "checkout", "-q", "main")
	p.write(t, "main2.go", "package main\n")
	extGit(t, p.code, "add", "-A")
	extGit(t, p.code, "commit", "-q", "-m", "main moves on")
	extGit(t, p.code, "checkout", "-q", "work")
	extGit(t, p.code, "rebase", "-q", "main")
}

func TestLinkCommit_RecordsThePatchID(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	ids := commitPatchIDs(t, storeDir, feat)
	if len(ids) != 3 {
		t.Fatalf("edges = %d, want 3", len(ids))
	}
	for hash, pid := range ids {
		if want := commitPatchID(p.code, hash); pid == "" || pid != want {
			t.Errorf("edge %s patch id = %q, want %q", hash[:8], pid, want)
		}
	}
}

// A rebased commit's old object stays in the repo until gc. The link is stale
// as soon as no branch reaches it, so the repair must not wait for gc.
func TestRelinkCommits_RepairsBeforeGC(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	before := commitEdges(t, storeDir, feat)
	rebaseKeepingOldObjects(t, p)
	for old := range before {
		if extGit(t, p.code, "cat-file", "-t", old) != "commit" {
			t.Fatal("setup: the old commit should still be an object")
		}
	}
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Repaired 3 commit link(s). 0 link(s)") {
		t.Fatalf("summary:\n%s", out.String())
	}
	after := commitEdges(t, storeDir, feat)
	for _, h := range strings.Fields(extGit(t, p.code, "log", "--format=%H", "main..work")) {
		if _, ok := after[h]; !ok {
			t.Errorf("live commit %s is not linked:\n%s", h[:8], out.String())
		}
	}
	// The repaired link carries the patch id forward.
	for hash, pid := range commitPatchIDs(t, storeDir, feat) {
		if pid == "" {
			t.Errorf("repaired edge %s lost its patch id", hash[:8])
		}
	}
}

// A reword changes the subject, so subject and author time cannot match. The
// change itself is the same, so the patch id finds the commit.
func TestRelinkCommits_FollowsARewordByPatchID(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	old := extGit(t, p.code, "rev-parse", "HEAD")
	extGit(t, p.code, "commit", "-q", "--amend", "-m", "tidy the parser, reworded")
	reworded := extGit(t, p.code, "rev-parse", "HEAD")
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	after := commitEdges(t, storeDir, feat)
	if after[reworded] != old || len(after) != 3 {
		t.Fatalf("reworded commit not relinked (edges %v):\n%s", after, out.String())
	}
	node, err := htmlparse.ParseFile(workitem.NodePath(storeDir, feat))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range node.Edges[string(RelCommittedIn)] {
		if e.TargetID == reworded && e.Title != "tidy the parser, reworded" {
			t.Errorf("relinked edge title = %q, want the new subject", e.Title)
		}
	}
}

// The same repair works from the recorded patch id alone, after gc removed the
// old commit object.
func TestRelinkCommits_FollowsARewordAfterGC(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	extGit(t, p.code, "commit", "-q", "--amend", "-m", "tidy the parser, reworded")
	reworded := extGit(t, p.code, "rev-parse", "HEAD")
	extGit(t, p.code, "reflog", "expire", "--expire=now", "--all")
	extGit(t, p.code, "gc", "-q", "--prune=now")
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := commitEdges(t, storeDir, feat)[reworded]; !ok {
		t.Fatalf("reworded commit not relinked after gc:\n%s", out.String())
	}
}

// A ref outside branches, remotes and tags (a `wipnote pr tidy` backup ref)
// keeps an old commit alive as an object. It must not count as a live commit,
// neither as "still reachable" nor as the replacement.
func TestRelinkCommits_IgnoresBackupRefs(t *testing.T) {
	p, storeDir, feat := relinkProject(t)
	extGit(t, p.code, "update-ref", "refs/wipnote/backup/work/20260102T000000Z", "HEAD")
	rebaseKeepingOldObjects(t, p)
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Repaired 3 commit link(s). 0 link(s)") {
		t.Fatalf("summary:\n%s", out.String())
	}
	live := map[string]bool{}
	for _, h := range strings.Fields(extGit(t, p.code, "log", "--format=%H", "main..work")) {
		live[h] = true
	}
	for h := range commitEdges(t, storeDir, feat) {
		if !live[h] {
			t.Errorf("edge %s points at a commit no branch reaches", h[:8])
		}
	}
}

// A link to a commit that a branch still reaches is left alone.
func TestRelinkCommits_LeavesReachableLinksAlone(t *testing.T) {
	_, storeDir, feat := relinkProject(t)
	before := commitEdges(t, storeDir, feat)
	var out bytes.Buffer
	if err := runRelinkCommits(&out, feat, false); err != nil {
		t.Fatal(err)
	}
	after := commitEdges(t, storeDir, feat)
	if !strings.Contains(out.String(), "Repaired 0 commit link(s). 0 link(s)") || len(after) != len(before) {
		t.Fatalf("a reachable link changed:\n%s", out.String())
	}
}
