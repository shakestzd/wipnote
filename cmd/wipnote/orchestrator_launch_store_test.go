package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
)

// hookConfig loads the config a hook event in dir would read.
func hookConfig(dir string) (hooks.OrchestratorConfig, bool) {
	return hooks.LoadOrchestratorConfig(filepath.Join(hooks.ResolveProjectDir(dir, ""), ".wipnote"))
}

func gitRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	return repo
}

func TestEnableGuidance_ConcurrentConfigSurvives(t *testing.T) {
	root := launchFixture(t)
	path := filepath.Join(root, ".wipnote", "orchestrator.json")
	const strict = `{"enabled":true,"mode":"strict"}`
	beforeGuidanceWrite = func() {
		if err := os.WriteFile(path, []byte(strict), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeGuidanceWrite = func() {} })
	enableGuidanceAtLaunch(root, false)
	if got, err := os.ReadFile(path); err != nil || string(got) != strict {
		t.Fatalf("config = %q (err %v), want %q", got, err, strict)
	}
}

func TestEnableGuidance_ShadowStore(t *testing.T) {
	launchFixture(t)
	repo := gitRepo(t)
	if _, _, err := paths.CreateExternalStore(repo, paths.OriginLauncher, nil); err != nil {
		t.Fatal(err)
	}
	enableGuidanceAtLaunch(repo, false)
	if cfg, ok := hookConfig(repo); !ok || cfg.Mode != "guidance" {
		t.Fatalf("hook reads %+v ok=%v, want guidance", cfg, ok)
	}
	if _, err := os.Stat(filepath.Join(repo, ".wipnote")); !os.IsNotExist(err) {
		t.Fatalf("a store appeared in the repo, stat err=%v", err)
	}
}

func TestEnableGuidance_LinkedWorktree(t *testing.T) {
	launchFixture(t)
	repo := gitRepo(t)
	// A store marker: a bare .wipnote/ is no store since bug-3b6dcfb8.
	if err := os.MkdirAll(filepath.Join(repo, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(t.TempDir(), "linked")
	gitIn(t, repo, "worktree", "add", "-q", tree)
	enableGuidanceAtLaunch(tree, false)
	if cfg, ok := hookConfig(tree); !ok || cfg.Mode != "guidance" {
		t.Fatalf("hook reads %+v ok=%v, want guidance", cfg, ok)
	}
}

func TestEnableGuidance_NoStoreCreatesNothing(t *testing.T) {
	launchFixture(t)
	repo := gitRepo(t)
	enableGuidanceAtLaunch(repo, false)
	if _, err := os.Stat(filepath.Join(repo, ".wipnote")); !os.IsNotExist(err) {
		t.Fatalf("a store was created, stat err=%v", err)
	}
	if _, ok := hookConfig(repo); ok {
		t.Fatal("a config was written for a project with no store")
	}
}

func TestEnableGuidance_SkippedInSubagent(t *testing.T) {
	root := launchFixture(t)
	t.Setenv("WIPNOTE_PARENT_SESSION", "parent-session")
	t.Setenv("WIPNOTE_NESTING_DEPTH", "1")
	enableGuidanceAtLaunch(root, false)
	if _, err := os.Stat(filepath.Join(root, ".wipnote", "orchestrator.json")); !os.IsNotExist(err) {
		t.Fatalf("a subagent launch wrote a config, stat err=%v", err)
	}
}
