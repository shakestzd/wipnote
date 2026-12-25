package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestIsMainWorktree_MainRepo verifies that isMainWorktreeWith returns true for
// the primary worktree (where --git-common-dir == --git-dir).
func TestIsMainWorktree_MainRepo(t *testing.T) {
	tmpDir := os.Getenv("TMPDIR")
	if tmpDir == "" {
		tmpDir = t.TempDir()
	}
	base, err := os.MkdirTemp(tmpDir, "wipnote-iso-main-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })

	mainRepo := filepath.Join(base, "main")
	if err := os.MkdirAll(mainRepo, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := exec.Command("git", "-C", mainRepo, "init", "-b", "main").Run(); err != nil {
		t.Skip("git init failed:", err)
	}
	_ = exec.Command("git", "-C", mainRepo, "config", "user.email", "test@test.com").Run()
	_ = exec.Command("git", "-C", mainRepo, "config", "user.name", "Test").Run()
	if err := os.WriteFile(filepath.Join(mainRepo, "README"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", mainRepo, "add", "README").Run()
	if err := exec.Command("git", "-C", mainRepo, "commit", "-m", "init").Run(); err != nil {
		t.Skip("git commit failed:", err)
	}

	// In the primary worktree, --git-common-dir and --git-dir should produce the same path.
	got := isMainWorktree(mainRepo)
	if !got {
		t.Errorf("isMainWorktree(mainRepo) = false, want true for primary worktree")
	}
}

// TestIsMainWorktree_LinkedWorktree verifies that isMainWorktreeWith returns
// false for a linked worktree (where --git-dir is under .git/worktrees/).
func TestIsMainWorktree_LinkedWorktree(t *testing.T) {
	tmpDir := os.Getenv("TMPDIR")
	if tmpDir == "" {
		tmpDir = t.TempDir()
	}
	base, err := os.MkdirTemp(tmpDir, "wipnote-iso-linked-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })

	mainRepo := filepath.Join(base, "main")
	if err := os.MkdirAll(mainRepo, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := exec.Command("git", "-C", mainRepo, "init", "-b", "main").Run(); err != nil {
		t.Skip("git init failed:", err)
	}
	_ = exec.Command("git", "-C", mainRepo, "config", "user.email", "test@test.com").Run()
	_ = exec.Command("git", "-C", mainRepo, "config", "user.name", "Test").Run()
	if err := os.WriteFile(filepath.Join(mainRepo, "README"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", mainRepo, "add", "README").Run()
	if err := exec.Command("git", "-C", mainRepo, "commit", "-m", "init").Run(); err != nil {
		t.Skip("git commit failed:", err)
	}

	// Create a linked worktree.
	linkedPath := filepath.Join(base, "linked")
	if err := exec.Command("git", "-C", mainRepo, "worktree", "add", linkedPath, "-b", "wt-branch").Run(); err != nil {
		t.Skip("git worktree add failed:", err)
	}

	// A linked worktree should NOT be the main worktree.
	got := isMainWorktree(linkedPath)
	if got {
		t.Errorf("isMainWorktree(linkedPath) = true, want false for linked worktree")
	}
}

// TestReportMainWorktreeIsolation_Warning verifies that the report section
// surfaces isolation guidance when running in a primary worktree. Per roborev
// #3647 this is an informational NOTE (a primary worktree may legitimately be a
// dedicated isolated clone), and it must condition the guidance on the checkout
// being SHARED rather than asserting unconditional risk.
func TestReportMainWorktreeIsolation_Warning(t *testing.T) {
	var b strings.Builder
	reportMainWorktreeIsolationTo(&b, true /* isMain */, "/repo")
	out := b.String()
	low := strings.ToLower(out)

	if !strings.Contains(low, "note") {
		t.Errorf("expected an informational NOTE for primary worktree, got:\n%s", out)
	}
	if !strings.Contains(low, "shared") {
		t.Errorf("expected the guidance to condition on a SHARED checkout (not flag isolated clones), got:\n%s", out)
	}
	if !strings.Contains(low, "worktree") {
		t.Errorf("expected 'worktree' mention in output, got:\n%s", out)
	}
	if !strings.Contains(low, "isolat") {
		t.Errorf("expected isolation guidance in output, got:\n%s", out)
	}
}
