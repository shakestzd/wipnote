package main

import (
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/htmlparse"
)

// trackBranchName is the branch recorded for a track, else withID.
func trackBranchName(trackID, withID string) string {
	if dir := quietStore(); dir != "" {
		for _, b := range gitlink.ForItem(filepath.Dir(dir), trackID) {
			if !strings.HasPrefix(b.Name, "delegate/") {
				return b.Name
			}
		}
	}
	return withID
}

// trackCommitGroups groups `git log --oneline` lines by feature: from the
// store's links where ids stay out of git, else from the subjects.
func trackCommitGroups(logLines []string) []featureGroup {
	dir := quietStore()
	if dir == "" {
		return groupByPrefix(logLines)
	}
	linked := itemsByCommit(dir)
	return groupCommits(logLines, func(c commitInfo) string {
		for sha, items := range linked {
			if strings.HasPrefix(sha, c.Hash) {
				return items[0]
			}
		}
		return ""
	})
}

// prText returns the name and body of a track's pull request. Where ids stay
// out of git, titles stand in for them.
func prText(trackID string, groups []featureGroup, diffStat string) (name, body string) {
	dir := quietStore()
	if dir == "" {
		return trackID, buildPRBody(trackID, groups, diffStat)
	}
	owner := filepath.Dir(dir)
	title := func(id string) string {
		if node, err := htmlparse.ParseFile(gitlink.ItemPath(owner, id)); err == nil {
			return strings.TrimSpace(gitlink.StripIDs(owner, node.Title))
		}
		return ""
	}
	named := make([]featureGroup, len(groups))
	for i, g := range groups {
		named[i] = featureGroup{FeatureID: title(g.FeatureID), Commits: g.Commits}
	}
	if name = title(trackID); name == "" {
		name = "track"
	}
	return name, gitlink.StripIDs(owner, buildPRBody(name, named, diffStat))
}
