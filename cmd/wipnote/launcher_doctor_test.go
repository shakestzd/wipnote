package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLauncherDoctor_DivergedMain(t *testing.T) {
	repoRoot := t.TempDir()
	if err := exec.Command("git", "-C", repoRoot, "init", "-q", "-b", "main").Run(); err != nil {
		t.Skip("git init failed:", err)
	}
	_ = exec.Command("git", "-C", repoRoot, "config", "user.email", "test@test.com").Run()
	_ = exec.Command("git", "-C", repoRoot, "config", "user.name", "Test").Run()
	readme := filepath.Join(repoRoot, "README.md")
	if err := os.WriteFile(readme, []byte("init"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repoRoot, "add", "README.md").Run()
	_ = exec.Command("git", "-C", repoRoot, "commit", "-q", "-m", "initial").Run()
	dirty := filepath.Join(repoRoot, "dirty.txt")
	if err := os.WriteFile(dirty, []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	report := runDoctorReport(repoRoot)
	if !strings.Contains(strings.ToLower(report), "dirty") &&
		!strings.Contains(strings.ToLower(report), "uncommitted") {
		t.Errorf("expected dirty/uncommitted in report, got:\n%s", report)
	}
	if !strings.Contains(report, "worktree") && !strings.Contains(report, "commit") {
		t.Errorf("expected remediation hint in report, got:\n%s", report)
	}
}

func TestLauncherDoctor_StaleWorktree(t *testing.T) {
	repoRoot := t.TempDir()
	if err := exec.Command("git", "-C", repoRoot, "init", "-q", "-b", "main").Run(); err != nil {
		t.Skip("git init failed:", err)
	}
	_ = exec.Command("git", "-C", repoRoot, "config", "user.email", "test@test.com").Run()
	_ = exec.Command("git", "-C", repoRoot, "config", "user.name", "Test").Run()
	readme := filepath.Join(repoRoot, "README.md")
	if err := os.WriteFile(readme, []byte("init"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repoRoot, "add", "README.md").Run()
	_ = exec.Command("git", "-C", repoRoot, "commit", "-q", "-m", "initial").Run()
	worktreePath := filepath.Join(repoRoot, ".claude", "worktrees", "feat-testXX")
	if err := os.MkdirAll(filepath.Dir(worktreePath), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repoRoot, "worktree", "add", "-q", worktreePath, "-b", "yolo-feat-testXX").Run()
	if err := os.RemoveAll(worktreePath); err != nil {
		t.Fatal(err)
	}
	report := runDoctorReport(repoRoot)
	if !strings.Contains(report, "stale") && !strings.Contains(report, "feat-testXX") {
		t.Errorf("expected stale worktree mention in report, got:\n%s", report)
	}
	if strings.Contains(strings.ToLower(report), "pruned") || strings.Contains(report, "deleted") {
		t.Errorf("doctor should be non-destructive by default, got:\n%s", report)
	}
}

// TestLauncherDoctor_ReportsIgnoredStore checks that `launcher doctor` names
// the rule that ignores new store files, and stays quiet when a negation
// re-includes them.
func TestLauncherDoctor_ReportsIgnoredStore(t *testing.T) {
	repoRoot, _ := setupIgnoredWipnoteRepo(t)
	report := runDoctorReport(repoRoot)
	for _, want := range []string{"IGNORED", ".gitignore:1:.wipnote/", ".wipnote/sessions/"} {
		if !strings.Contains(report, want) {
			t.Errorf("doctor report should contain %q:\n%s", want, report)
		}
	}

	negated := ".wipnote/*\n!.wipnote/features/\n!.wipnote/bugs/\n!.wipnote/spikes/\n!.wipnote/tracks/\n!.wipnote/plans/\n"
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte(negated), 0o644); err != nil {
		t.Fatal(err)
	}
	if report := runDoctorReport(repoRoot); strings.Contains(report, "IGNORED") {
		t.Errorf("re-included store files must not be reported as ignored:\n%s", report)
	}
}

// TestLauncherDoctor_NoStoreNoIgnoreReport: a repo whose store is kept outside
// it has no store files to commit, so an ignore rule there is not a fault.
func TestLauncherDoctor_NoStoreNoIgnoreReport(t *testing.T) {
	repoRoot, _ := setupIgnoredWipnoteRepo(t)
	if err := os.RemoveAll(filepath.Join(repoRoot, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	if report := runDoctorReport(repoRoot); strings.Contains(report, "IGNORED") {
		t.Errorf("no in-repo store, so nothing to report:\n%s", report)
	}
}
