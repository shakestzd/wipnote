package main

import (
	"path/filepath"
	"testing"

	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/paths"
)

func TestCommitItems_ReadersFollowTheStoreLinks(t *testing.T) {
	p := newExternalProject(t)
	owner, err := ensureExternalStore(p.code, paths.OriginInit)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(owner, ".wipnote")
	id := createItem(t, dir, "feature", "Add login page", testSetupTrack(t, dir))
	writeSourceFile(t, p.code, "login.go")
	provGit(t, p.code, "add", "login.go")
	provGit(t, p.code, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "add login page")
	sha := provGit(t, p.code, "rev-parse", "HEAD")
	if err := runLinkCommit("feature", id, sha); err != nil {
		t.Fatal(err)
	}
	if hits := storeCommitTrace(sha[:10]); len(hits) != 1 || hits[0].FeatureID != id {
		t.Errorf("commit → item = %+v, want %s", hits, id)
	}
	seen := []dbpkg.TraceResult{{CommitHash: sha, SessionID: "s1"}}
	if got := withStoreLinks(seen, sha); len(got) != 1 || got[0].FeatureID != id || got[0].SessionID != "s1" {
		t.Errorf("traced commit = %+v, want its session kept and %s added", got, id)
	}
	if commits, files := trackHistory(dir, []string{id}, 10); len(commits) != 1 || len(files) != 1 {
		t.Errorf("context pack history = %v %v, want the commit and its file", commits, files)
	}
	if got := gitCommitHashesForWorkItem(owner, id); len(got) != 1 || got[0] != sha {
		t.Errorf("item → commits = %v, want %s", got, sha)
	}
}
