package worktree_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/worktree"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func TestAddWorktree_UsesExplicitStartPoint(t *testing.T) {
	dir := setupGitRepo(t)
	base := gitOut(t, dir, "rev-parse", "HEAD")
	// Move HEAD to a side branch one commit ahead of base.
	gitOut(t, dir, "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(dir, "side.txt"), []byte("side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, dir, "add", "side.txt")
	gitOut(t, dir, "commit", "-q", "-m", "side")
	head := gitOut(t, dir, "rev-parse", "HEAD")

	path := filepath.Join(dir, ".claude", "worktrees", "lanes", "trk-x", "feat-x")
	got, created, err := worktree.AddWorktree(dir, path, "feature/feat-x", base)
	if err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	if !created || got != path {
		t.Errorf("AddWorktree = %q created=%v, want %q created=true", got, created, path)
	}
	tip := gitOut(t, dir, "rev-parse", "refs/heads/feature/feat-x")
	if tip != base || tip == head {
		t.Errorf("branch tip = %s, want start point %s (HEAD is %s)", tip, base, head)
	}
}

func TestAddWorktree_RequiresStartPoint(t *testing.T) {
	dir := setupGitRepo(t)
	path := filepath.Join(dir, ".claude", "worktrees", "lanes", "trk-y", "feat-y")
	if _, _, err := worktree.AddWorktree(dir, path, "feature/feat-y", ""); err == nil {
		t.Fatal("want an error when no start point is given")
	}
}
