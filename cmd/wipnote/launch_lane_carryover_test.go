package main

// Tests for the pull request review claim on feat-7e33d2ab: a launch that
// starts an item which is not started yet must still carry the main
// checkout's uncommitted tracked edits into the lane worktree that start
// creates, and show the dirty-main advisory once.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/launcher/plan"
)

// setupDevCodexMarketplace lays out a dev Codex marketplace in repo and puts
// a fake codex binary first on PATH, so launchCodexDev runs its setup without
// a real Codex install.
func setupDevCodexMarketplace(t *testing.T, repo string) {
	t.Helper()
	mp := filepath.Join(repo, "port", "packages", "codex-marketplace")
	files := map[string]string{
		"marketplace.json":                          `{"plugins":[{"name":"wipnote","source":{"source":"local","path":"./.agents/plugins"}}]}`,
		".agents/plugins/.codex-plugin/plugin.json": `{"name":"wipnote"}`,
		".agents/plugins/hooks.json":                `{"hooks":{}}`,
	}
	for rel, body := range files {
		p := filepath.Join(mp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nset -eu\nif [ \"$1\" = plugin ] && [ \"$2\" = marketplace ] && [ \"$3\" = add ]; then\n  mkdir -p \"$HOME/.codex\"\n  printf '[marketplaces.wipnote]\\nsource = \"%s\"\\n' \"$4\" > \"$HOME/.codex/config.toml\"\nfi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// dirtyMainCheckout commits a tracked file in root and then edits it, so the
// main checkout holds an uncommitted tracked change.
func dirtyMainCheckout(t *testing.T, root string) {
	t.Helper()
	p := filepath.Join(root, "carry.txt")
	if err := os.WriteFile(p, []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	provGit(t, root, "add", "carry.txt")
	provGit(t, root, "commit", "-q", "-m", "add carry.txt")
	if err := os.WriteFile(p, []byte("base\nuncommitted edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assertCarriedOnce checks that the lane worktree holds the main checkout's
// edit and that the launch printed the dirty-main advisory exactly once.
func assertCarriedOnce(t *testing.T, root, trackID, feat, workDir, out string) {
	t.Helper()
	assertLaneWorktree(t, root, trackID, feat, workDir)
	got, err := os.ReadFile(filepath.Join(workDir, "carry.txt"))
	if err != nil || !strings.Contains(string(got), "uncommitted edit") {
		t.Errorf("lane worktree did not get the main checkout's edit: %q (%v)", got, err)
	}
	if n := strings.Count(out, "Dirty main detected"); n != 1 {
		t.Errorf("dirty-main advisory shown %d times, want 1; output:\n%s", n, out)
	}
	if main, _ := os.ReadFile(filepath.Join(root, "carry.txt")); !strings.Contains(string(main), "uncommitted edit") {
		t.Errorf("main checkout lost its edit: %q", main)
	}
}

// The claim: a Codex launch of an item that is not started yet runs the
// start first, which now creates the lane worktree. The resolution that
// follows then reports a reused worktree and skips the carryover.
func TestCodexLaunch_UnstartedItemCarriesEditsIntoNewLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Codex Carry", trackID)
	dirtyMainCheckout(t, tmpDir)
	setupDevCodexMarketplace(t, tmpDir)
	// A CI or devcontainer runtime plans a managed worktree for a work item
	// and only warns about a dirty main; enforced isolation would refuse it.
	t.Setenv("CI", "true")
	t.Setenv("WIPNOTE_ENFORCE_ISOLATION", "")
	oldWD, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	origStart := runCodexFeatureStartFn
	runCodexFeatureStartFn = func(id string) error {
		return wiSetStatusWithAgent("feature", id, "in-progress", laneTestSession, "__root__")
	}
	t.Cleanup(func() { runCodexFeatureStartFn = origStart })
	var workDir string
	origExec := execCodexFn
	execCodexFn = func(o codexLaunchOpts) error { workDir = o.ProjectRoot; return nil }
	t.Cleanup(func() { execCodexFn = origExec })

	var err error
	out := captureStdout(t, func() {
		err = launchCodexDev("", false, false, false, nil, "", "", "", feat, false)
	})
	if err != nil {
		t.Fatalf("launch: %v\n%s", err, out)
	}
	assertCarriedOnce(t, tmpDir, trackID, feat, workDir, out)
}

// The same shape on the Antigravity launcher: it starts the item, then picks
// its work folder.
func TestAntigravityLaunch_UnstartedItemCarriesEditsIntoNewLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Antigravity Carry", trackID)
	dirtyMainCheckout(t, tmpDir)

	p := plan.LaunchPlan{
		IsolationMode:    plan.IsolationManagedWorktree,
		DirtyMainWarning: "Warning: launching on dirty protected branch.",
	}
	var workDir string
	var err error
	out := captureStdout(t, func() {
		opened, serr := startForLaunch(feat, func(id string) error {
			startForLaneTest(t, "feature", id)
			return nil
		})
		if serr != nil {
			t.Fatalf("start: %v", serr)
		}
		workDir, err = antigravityWorkDir(p, tmpDir, tmpDir, "", "", "", feat, opened, false)
	})
	if err != nil {
		t.Fatalf("work dir: %v", err)
	}
	assertCarriedOnce(t, tmpDir, trackID, feat, workDir, out)
}
