package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// setupGitRepo initialises a throwaway git repo in a temp dir, creates an
// initial commit, and returns the repo root path.
func setupGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	// Create an initial commit so git log works in all tests.
	run("commit", "--allow-empty", "-m", "init")
	return dir
}

// commitFile writes content to path inside repoDir and commits it.
// Returns the commit time (truncated to second for comparison).
func commitFile(t *testing.T, repoDir, relPath, content string) time.Time {
	t.Helper()
	fullPath := filepath.Join(repoDir, relPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", relPath, err)
	}

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("add", relPath)
	run("commit", "--allow-empty-message", "-m", "add "+relPath)

	// Capture the commit timestamp.
	out, err := exec.Command("git", "-C", repoDir, "log", "-1", "--format=%aI").Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	ts, err := parseGitTimestamp(string([]byte(out[:len(out)-1]))) // strip newline
	if err != nil {
		t.Fatalf("parseGitTimestamp: %v", err)
	}
	return ts.Truncate(time.Second)
}

// --- parseGitTimestamp ---

// --- gitLastModified ---

// --- gitFirstAdded ---

// --- gitFileTimestamps ---

func TestGitFileTimestamps_TwoCommits_CreatedIsOldest(t *testing.T) {
	repoDir := setupGitRepo(t)
	firstTime := commitFile(t, repoDir, "feat.html", "v1")
	secondTime := commitFile(t, repoDir, "feat.html", "v2")

	path := filepath.Join(repoDir, "feat.html")
	created, updated, err := gitFileTimestamps(repoDir, path)
	if err != nil {
		t.Fatalf("gitFileTimestamps: %v", err)
	}
	if created.Truncate(time.Second) != firstTime {
		t.Errorf("created: got %v, want %v (first commit)", created, firstTime)
	}
	if updated.Truncate(time.Second) != secondTime {
		t.Errorf("updated: got %v, want %v (second commit)", updated, secondTime)
	}
	if !created.Before(updated) && created != updated {
		t.Errorf("created should not be after updated: created=%v updated=%v", created, updated)
	}
}

// --- applyGitTimestamps ---

func TestApplyGitTimestamps_UntrackedFallsBackToHTML(t *testing.T) {
	repoDir := setupGitRepo(t)
	path := filepath.Join(repoDir, "new.html")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	htmlCreated := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	htmlUpdated := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)

	created, updated := applyGitTimestamps(repoDir, path, htmlCreated, htmlUpdated)
	if !created.Equal(htmlCreated) {
		t.Errorf("created: got %v, want HTML fallback %v", created, htmlCreated)
	}
	if !updated.Equal(htmlUpdated) {
		t.Errorf("updated: got %v, want HTML fallback %v", updated, htmlUpdated)
	}
}

func TestApplyGitTimestamps_CommittedOverridesHTML(t *testing.T) {
	repoDir := setupGitRepo(t)
	gitTime := commitFile(t, repoDir, "feat.html", "v1")

	path := filepath.Join(repoDir, "feat.html")
	// Provide stale HTML timestamps (simulating drifted data-created/data-updated).
	htmlCreated := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	htmlUpdated := time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)

	created, updated := applyGitTimestamps(repoDir, path, htmlCreated, htmlUpdated)

	// Git timestamps should win over stale HTML attributes.
	if created.Truncate(time.Second) != gitTime {
		t.Errorf("created: got %v, want git time %v", created, gitTime)
	}
	if updated.Truncate(time.Second) != gitTime {
		t.Errorf("updated: got %v, want git time %v", updated, gitTime)
	}
}

func TestApplyGitTimestamps_NonGitDir_FallsBackToHTML(t *testing.T) {
	dir := t.TempDir() // not a git repo
	path := filepath.Join(dir, "feat.html")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	htmlCreated := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	htmlUpdated := time.Date(2024, 3, 16, 0, 0, 0, 0, time.UTC)

	created, updated := applyGitTimestamps(dir, path, htmlCreated, htmlUpdated)
	if !created.Equal(htmlCreated) {
		t.Errorf("non-git dir: created %v, want HTML fallback %v", created, htmlCreated)
	}
	if !updated.Equal(htmlUpdated) {
		t.Errorf("non-git dir: updated %v, want HTML fallback %v", updated, htmlUpdated)
	}
}
