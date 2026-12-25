package main

import (
	"path/filepath"

	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
)

// quietStore returns the store of a project that keeps ids out of git, else "".
func quietStore() string {
	dir, err := findWipnoteDir()
	if err != nil || gitlink.IDsAllowed(filepath.Dir(dir)) {
		return ""
	}
	return dir
}

// branchLinkedCommits returns the reachable commits on the branches recorded
// for id, and the commits they landed as.
func branchLinkedCommits(repoRoot, id string) []string {
	var hashes []string
	for _, b := range gitlink.ForItem(paths.StoreOwnerFor(repoRoot), id) {
		own, landed, _ := gitlink.Commits(repoRoot, b)
		for _, sha := range append(own, landed...) {
			if !gitlink.Unreachable(repoRoot, sha) {
				hashes = append(hashes, sha)
			}
		}
	}
	return hashes
}

// itemsByCommit maps each commit to the items linked to it in the store. It is
// empty where commit messages carry the ids, which callers read already.
func itemsByCommit(wipnoteDir string) map[string][]string {
	if gitlink.IDsAllowed(filepath.Dir(wipnoteDir)) {
		return nil
	}
	items := map[string][]string{}
	for _, sub := range []string{"features", "bugs", "spikes"} {
		files, _ := filepath.Glob(filepath.Join(wipnoteDir, sub, "*.html"))
		for _, f := range files {
			if n, err := htmlparse.ParseFile(f); err == nil {
				for _, e := range n.Edges[string(RelCommittedIn)] {
					items[e.TargetID] = append(items[e.TargetID], n.ID)
				}
			}
		}
	}
	return items
}

// storeCommitTrace answers `wipnote lineage <sha>` from the items' own links.
func storeCommitTrace(sha string) []dbpkg.TraceResult {
	dir, err := findWipnoteDir()
	if err != nil {
		return nil
	}
	full, msg, _, err := resolveCommitFromRepo(paths.CodeRoot(filepath.Dir(dir)), sha)
	if err != nil {
		return nil
	}
	var hits []dbpkg.TraceResult
	for _, id := range itemsByCommit(dir)[full] {
		if n, err := htmlparse.ParseFile(workitem.NodePath(dir, id)); err == nil {
			hits = append(hits, dbpkg.TraceResult{CommitHash: full, Message: msg, FeatureID: id, TrackID: n.TrackID})
		}
	}
	return hits
}

// withStoreLinks names the item on each traced commit that has none, or
// returns the store's own trace when the query found no commit.
func withStoreLinks(commits []dbpkg.TraceResult, sha string) []dbpkg.TraceResult {
	if len(commits) == 0 {
		return storeCommitTrace(sha)
	}
	for i := range commits {
		if c := &commits[i]; c.FeatureID == "" {
			for _, l := range storeCommitTrace(c.CommitHash) {
				c.FeatureID, c.TrackID = l.FeatureID, l.TrackID
			}
		}
	}
	return commits
}
