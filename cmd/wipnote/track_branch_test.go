package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

func TestTrackPRText_SharedRepoUsesTitles(t *testing.T) {
	p := newExternalProject(t)
	owner, err := ensureExternalStore(p.code, paths.OriginInit)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(owner, ".wipnote")
	track := testSetupTrack(t, dir)
	id := createItem(t, dir, "feature", "Add login page", track)
	sha := provGit(t, p.code, "rev-parse", "HEAD")
	if err := runLinkCommit("feature", id, sha); err != nil {
		t.Fatal(err)
	}
	groups := trackCommitGroups([]string{sha[:9] + " first", "abcdef123 other"})
	if len(groups) != 2 || groups[0].FeatureID != id || groups[1].FeatureID != "" {
		t.Fatalf("groups = %+v, want one for %s and one unattributed", groups, id)
	}
	name, body := prText(track, groups, " a.go | 2 +-")
	if !strings.Contains(body, "**Add login page** (1 commits)") || strings.Contains(name+body, id) || strings.Contains(name+body, track) {
		t.Errorf("name=%q body:\n%s", name, body)
	}
}
