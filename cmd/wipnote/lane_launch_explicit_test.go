package main

// Test for tenth-review finding 3 on feat-7e33d2ab: a launch that names an
// explicit worktree in another repository is not the lane worktree its item
// start just opened, even when the two paths end the same way. Before, a
// suffix match counted it as new and applied main's tracked edits there.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/launcher/plan"
)

func TestAntigravityLaunch_ExplicitWorktreeInOtherRepoGetsNoCarryover(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Explicit Elsewhere", trackID)
	dirtyMainCheckout(t, tmpDir)

	opened, err := startForLaunch(feat, func(id string) error {
		startForLaneTest(t, "feature", id)
		return nil
	})
	if err != nil || opened == "" {
		t.Fatalf("start opened no lane: %q, %v", opened, err)
	}
	rel := filepath.Join(".claude", "worktrees", "lanes", trackID, feat)

	// A second repository with a worktree at the same relative lane path.
	other := filepath.Join(t.TempDir(), "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	provGit(t, other, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(other, "carry.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	provGit(t, other, "add", "carry.txt")
	provGit(t, other, "commit", "-q", "-m", "seed")
	explicit := filepath.Join(other, rel)
	provGit(t, other, "worktree", "add", "-q", "-b", "elsewhere", explicit)

	p := plan.LaunchPlan{
		IsolationMode:    plan.IsolationManagedWorktree,
		DirtyMainWarning: "Warning: launching on dirty protected branch.",
	}
	var workDir string
	out := captureStdout(t, func() {
		workDir, err = antigravityWorkDir(p, tmpDir, tmpDir, explicit, "", "", feat, opened, false)
	})
	if err != nil {
		t.Fatalf("work dir: %v", err)
	}
	if workDir != explicit {
		t.Fatalf("work dir = %q, want the explicit path %q", workDir, explicit)
	}
	if got, _ := os.ReadFile(filepath.Join(explicit, "carry.txt")); strings.Contains(string(got), "uncommitted edit") {
		t.Errorf("main's edit was applied in another repository's worktree: %q", got)
	}
	if n := strings.Count(out, "Dirty main detected"); n != 0 {
		t.Errorf("dirty-main advisory shown %d times for a reused worktree, want 0; output:\n%s", n, out)
	}
}
