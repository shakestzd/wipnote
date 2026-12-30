package config

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// On macOS and Windows AGENTS.md also opens agents.md, the name that git holds.
func TestListTellsTrackedInAnyLetterCase(t *testing.T) {
	c := newConfig(t)
	project := c.project.given
	held := fixture(t, project, "agents.md", "text")
	fixture(t, project, "CLAUDE.md", "text")
	for _, args := range [][]string{{"init", "-q"}, {"add", "agents.md"}} {
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	sameName := sameFile(held, filepath.Join(project, "AGENTS.md"))
	if !sameName {
		fixture(t, project, "AGENTS.md", "another file")
	}
	entries, err := c.List()
	if err != nil || len(entries) != 2 {
		t.Fatalf("%+v %v", entries, err)
	}
	for _, e := range entries {
		if want := sameName && filepath.Base(e.Path) == "AGENTS.md"; e.Tracked != want {
			t.Errorf("%s: tracked %v, want %v", e.Path, e.Tracked, want)
		}
	}
}
