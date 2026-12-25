package main

import (
	"path/filepath"

	"github.com/shakestzd/wipnote/core/workitem"
)

// storeFolder is one folder of a .wipnote store and how git treats it.
type storeFolder struct {
	dir      string // folder name under .wipnote/
	itemType string // work-item type it holds, or "" for none
	made     bool   // `wipnote init` makes it
	tracked  bool   // its files must reach git
	queued   bool   // a status change queues a commit for its file
	planned  bool   // plan commands commit its YAML and HTML under any commit policy
}

// storeFolders is the one list that init, the commit queue and the ignored-store
// check share. Plans and tracks must reach git but are never queued: plans have
// their own commit path, which writes the YAML and HTML together.
var storeFolders = []storeFolder{
	{dir: "features", itemType: "feature", made: true, tracked: true, queued: true},
	{dir: "bugs", itemType: "bug", made: true, tracked: true, queued: true},
	{dir: "spikes", itemType: "spike", made: true, tracked: true, queued: true},
	{dir: "tracks", itemType: "track", made: true, tracked: true},
	{dir: "plans", itemType: "plan", tracked: true, planned: true},
	{dir: "sessions", made: true},
}

// newFileNames returns the names the store would give a new item in f. The id is
// fresh, because git never reports a tracked file as ignored.
func (f storeFolder) newFileNames() []string {
	id := workitem.GenerateID(f.itemType, "ignore probe")
	if f.planned {
		return []string{id + ".yaml", id + ".html"}
	}
	return []string{id + ".html"}
}

// ignoredStoreFolder is a tracked store folder and a rule that ignores its new files.
type ignoredStoreFolder struct {
	path string // repo-relative, with a trailing slash
	rule string // <source>:<line>:<pattern>
}

// ignoredStoreFolders asks git about each folder wipnote commits to. Each needs
// its own probe, because a rule can ignore or re-include one folder alone. A
// folder appears once for each rule, because a plan's two files can match two.
// Under policy none only plans count, because only plan commands still commit.
func ignoredStoreFolders(repoRoot string) []ignoredStoreFolder {
	policyNone := workitemArtifactCommitPolicyForEnv() == workitemArtifactCommitPolicyNone
	var out []ignoredStoreFolder
	for _, f := range storeFolders {
		if !f.tracked || (policyNone && !f.planned) {
			continue
		}
		lastRule := ""
		for _, name := range f.newFileNames() {
			rule, ignored := isGitIgnored(repoRoot, filepath.Join(".wipnote", f.dir, name))
			if ignored && rule != lastRule {
				out = append(out, ignoredStoreFolder{path: ".wipnote/" + f.dir + "/", rule: rule})
				lastRule = rule
			}
		}
	}
	return out
}
