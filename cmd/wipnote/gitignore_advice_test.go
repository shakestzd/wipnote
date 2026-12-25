package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// setupIgnoredWipnoteRepo builds a real git repo under /tmp whose repo-level
// .gitignore ignores the whole .wipnote/ tree (the GH#172 misconfiguration)
// and returns the repo root plus the repo-relative path of an untracked
// work-item artifact written under it.
func setupIgnoredWipnoteRepo(t *testing.T) (repoRoot, artifactRel string) {
	t.Helper()
	tmpParent, err := os.MkdirTemp("/tmp", "wipnote-gitignore-*")
	if err != nil {
		t.Fatalf("MkdirTemp /tmp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tmpParent) })
	repoRoot = setupWorktreeGitRepoIn(t, tmpParent)
	gitMustCommitInitial(t, repoRoot)
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte(".wipnote/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	artifactRel = filepath.Join(".wipnote", "features", "feat-ignored.html")
	abs := filepath.Join(repoRoot, artifactRel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte(`<article id="feat-ignored" data-status="done"></article>`), 0o644); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	return repoRoot, artifactRel
}

func TestIsGitIgnored(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)

	rule, ignored := isGitIgnored(repoRoot, artifactRel)
	if !ignored {
		t.Fatalf("%s should be ignored by the .wipnote/ rule", artifactRel)
	}
	if !strings.HasSuffix(rule, ".gitignore:1:.wipnote/") {
		t.Fatalf("rule = %q, want <source>:1:.wipnote/", rule)
	}
	if rule, ignored := isGitIgnored(repoRoot, "README.md"); ignored {
		t.Fatalf("tracked README.md must not be ignored, got rule %q", rule)
	}
	if _, ignored := isGitIgnored(t.TempDir(), artifactRel); ignored {
		t.Fatal("a non-git directory must read as not ignored")
	}
}

// TestIsGitIgnored_NegatedRuleIsNotIgnored is the regression test for the
// false warning on this repo's own .gitignore: `git check-ignore -v` reports a
// path re-included by a `!` negation as a match and exits 0, so trusting the
// verbose form flagged every new work item as uncommittable.
func TestIsGitIgnored_NegatedRuleIsNotIgnored(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)
	gitignore := ".wipnote/*\n!.wipnote/features/\n!.wipnote/**/*.html\n"
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte(gitignore), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if rule, ignored := isGitIgnored(repoRoot, artifactRel); ignored {
		t.Fatalf("%s is re-included by a negation, but was reported ignored by %q", artifactRel, rule)
	}
}

func TestOutboxCommitterClassifiesIgnoredPath(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)

	err := outboxCommitter(commitqueue.Intent{
		RepoRoot:   repoRoot,
		RelPaths:   []string{artifactRel},
		Message:    "wipnote: complete feat-ignored",
		WorkItemID: "feat-ignored",
	})
	if !errors.Is(err, commitqueue.ErrPathIgnored) {
		t.Fatalf("committer should classify an ignored path with ErrPathIgnored, got: %v", err)
	}
	if !strings.Contains(err.Error(), ".gitignore:1:.wipnote/") || !strings.Contains(err.Error(), ".wipnote/sessions/") {
		t.Fatalf("error should name the rule and the sessions-only remediation, got: %v", err)
	}
}

func TestRecordCommitIntentWarnsWhenPathIgnored(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)
	tmp := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) { return filepath.Join(tmp, "commit-outbox.ndjson"), nil }
	t.Cleanup(func() { commitOutboxPath = orig })

	var errBuf bytes.Buffer
	origStderr := stderr
	stderr = &errBuf
	t.Cleanup(func() { stderr = origStderr })

	if err := recordCommitIntent(repoRoot, []string{artifactRel}, "wipnote: complete feat-ignored", "feat-ignored", "complete"); err != nil {
		t.Fatalf("recordCommitIntent must still record the intent, got: %v", err)
	}
	ob, _ := openCommitOutbox(repoRoot)
	if pending, _ := ob.Pending(); len(pending) != 1 {
		t.Fatalf("expected the intent to be recorded despite the warning, got %d pending", len(pending))
	}
	if !strings.Contains(errBuf.String(), "ignored by git rule") {
		t.Fatalf("expected an enqueue-time gitignore warning, got: %q", errBuf.String())
	}
}

func TestFailIfPendingDeferredArtifactCommits_IgnoredPathExplainsGitignore(t *testing.T) {
	projectRoot := setupGateTestProject(t)
	initWorktreeGitRepo(t, projectRoot)
	if err := os.WriteFile(filepath.Join(projectRoot, ".gitignore"), []byte(".wipnote/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	tmpOutbox := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) { return filepath.Join(tmpOutbox, "commit-outbox.ndjson"), nil }
	t.Cleanup(func() { commitOutboxPath = orig })

	ob, _ := openCommitOutbox(projectRoot)
	if err := ob.Append(commitqueue.Intent{
		RepoRoot:   projectRoot,
		RelPaths:   []string{".wipnote/features/feat-gate.html"},
		Message:    "wipnote: complete feat-gate",
		WorkItemID: "feat-gate",
		Action:     "complete",
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	// GH#320: the inline flush dead-letters the ignored intent, and a
	// dead-lettered intent whose path git ignores is resolved, so the gate
	// passes and nothing is left pending.
	if err := failIfPendingDeferredArtifactCommits(projectRoot, "feat-gate", &strings.Builder{}); err != nil {
		t.Fatalf("ignored artifact intent must not block the gate: %v", err)
	}
	if pending, _ := ob.Pending(); len(pending) != 0 {
		t.Fatalf("ignored intent must leave pending, got %+v", pending)
	}
	if dl, _ := ob.DeadLettered(); len(dl) != 1 {
		t.Fatalf("ignored intent should be dead-lettered, got %+v", dl)
	}
}

// TestFailIfPendingDeferredArtifactCommits_PolicyNoneNeverBlocks pins GH#320.
func TestFailIfPendingDeferredArtifactCommits_PolicyNoneNeverBlocks(t *testing.T) {
	projectRoot := setupGateTestProject(t)
	t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "none")
	tmpOutbox := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) { return filepath.Join(tmpOutbox, "commit-outbox.ndjson"), nil }
	t.Cleanup(func() { commitOutboxPath = orig })

	ob, _ := openCommitOutbox(projectRoot)
	if err := ob.Append(commitqueue.Intent{
		RepoRoot: projectRoot, RelPaths: []string{".wipnote/features/feat-gate.html"},
		Message: "wipnote: complete feat-gate", WorkItemID: "feat-gate", Action: "complete",
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := failIfPendingDeferredArtifactCommits(projectRoot, "feat-gate", &strings.Builder{}); err != nil {
		t.Fatalf("policy none must not block on any intent: %v", err)
	}

}

// TestCommitQueueFlush_PrintsIgnoredIntentPerLine drives the real flush
// command against a repo that ignores .wipnote/ and asserts the intent is
// dead-lettered on the first attempt and reported.
func TestCommitQueueFlush_PrintsIgnoredIntentPerLine(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)
	isolateProjectDir(t, repoRoot)
	projectDirFlag = repoRoot
	t.Cleanup(func() { projectDirFlag = "" })
	tmp := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) { return filepath.Join(tmp, "commit-outbox.ndjson"), nil }
	t.Cleanup(func() { commitOutboxPath = orig })

	ob, _ := openCommitOutbox(repoRoot)
	if err := ob.Append(commitqueue.Intent{
		RepoRoot: repoRoot, RelPaths: []string{artifactRel},
		Message: "wipnote: complete feat-ignored", WorkItemID: "feat-ignored", Action: "complete",
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	cmd := commitQueueCmd()
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"flush", "--max-attempts", "1"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("flush: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "ignored=1") || !strings.Contains(out.String(), "ignored by git, moved to dead-letter") {
		t.Fatalf("flush should report the ignored intent per line, got:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "dead-lettered=1") {
		t.Fatalf("ignored intent must be dead-lettered:\n%s", out.String())
	}
	if pending, _ := ob.Pending(); len(pending) != 0 {
		t.Fatalf("ignored intent must leave the pending queue, got %+v", pending)
	}
	// Sanity: git really does refuse the path, so the classification is honest.
	if out, err := exec.Command("git", "-C", repoRoot, "add", "--", artifactRel).CombinedOutput(); err == nil {
		t.Fatalf("expected git add to refuse the ignored path, got success:\n%s", out)
	}
}

// redirectCommitOutbox points the commit outbox at a temp file for one test.
func redirectCommitOutbox(t *testing.T) *commitqueue.Outbox {
	t.Helper()
	path := filepath.Join(t.TempDir(), "commit-outbox.ndjson")
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) { return path, nil }
	t.Cleanup(func() { commitOutboxPath = orig })
	return commitqueue.NewOutbox(path)
}

// completeIntent is the intent `complete` records for a feature artifact.
func completeIntent(repoRoot, id string) commitqueue.Intent {
	return commitqueue.Intent{
		RepoRoot:   repoRoot,
		RelPaths:   []string{filepath.Join(".wipnote", "features", id+".html")},
		Message:    "wipnote: complete " + id,
		WorkItemID: id,
		Action:     "complete",
	}
}

// flushAfterComplete runs the deferred complete path's drain and returns what
// it printed.
func flushAfterComplete(t *testing.T, repoRoot, id string) string {
	t.Helper()
	var out strings.Builder
	flushOwnIntentsAfterComplete(filepath.Join(repoRoot, ".wipnote"), id, &out)
	return out.String()
}

// TestFlushAfterComplete_IgnoredPathDoesNotSuggestFlush is the regression test
// for bug-e59a0d57 (GH#172): `complete` moved the ignored intent to dead-letter
// and then said "pending intent recorded; run: wipnote commit-queue flush", the
// one command that cannot work and that had nothing left to flush.
func TestFlushAfterComplete_IgnoredPathDoesNotSuggestFlush(t *testing.T) {
	repoRoot, _ := setupIgnoredWipnoteRepo(t)
	ob := redirectCommitOutbox(t)
	if err := ob.Append(completeIntent(repoRoot, "feat-ignored")); err != nil {
		t.Fatalf("Append: %v", err)
	}

	out := flushAfterComplete(t, repoRoot, "feat-ignored")

	for _, wrong := range []string{"pending intent recorded", "run: wipnote commit-queue flush", "dead-letter clear"} {
		if strings.Contains(out, wrong) {
			t.Errorf("an ignored path must not be reported as %q:\n%s", wrong, out)
		}
	}
	for _, want := range []string{".gitignore:1:.wipnote/", "wipnote commit-queue dead-letter retry feat-ignored"} {
		if !strings.Contains(out, want) {
			t.Errorf("output should name %q:\n%s", want, out)
		}
	}
	if dl, _ := ob.DeadLettered(); len(dl) != 1 {
		t.Fatalf("the intent must be kept in dead-letter, got %+v", dl)
	}
}

// TestFlushAfterComplete_LastFailureNamesDeadLetter covers the same wrong
// advice for an ordinary failure: once the intent has used its last attempt it
// is no longer pending, so a flush would find nothing.
func TestFlushAfterComplete_LastFailureNamesDeadLetter(t *testing.T) {
	repoRoot := setupWorktreeGitRepo(t)
	ob := redirectCommitOutbox(t)
	in := completeIntent(repoRoot, "feat-missing") // no such file: git add fails
	in.Attempts = commitqueue.MaxAttempts - 1
	if err := ob.Append(in); err != nil {
		t.Fatalf("Append: %v", err)
	}

	out := flushAfterComplete(t, repoRoot, "feat-missing")

	if strings.Contains(out, "pending intent recorded") {
		t.Errorf("a dead-lettered intent is not pending:\n%s", out)
	}
	if !strings.Contains(out, "wipnote commit-queue dead-letter retry feat-missing") {
		t.Errorf("output should name the dead-letter remedy:\n%s", out)
	}
}

// TestFlushAfterComplete_RetryableFailureStillSuggestsFlush keeps the flush
// advice for the case it is right for: the intent is still queued.
func TestFlushAfterComplete_RetryableFailureStillSuggestsFlush(t *testing.T) {
	repoRoot := setupWorktreeGitRepo(t)
	ob := redirectCommitOutbox(t)
	if err := ob.Append(completeIntent(repoRoot, "feat-missing")); err != nil {
		t.Fatalf("Append: %v", err)
	}

	out := flushAfterComplete(t, repoRoot, "feat-missing")

	if !strings.Contains(out, "run: wipnote commit-queue flush") {
		t.Errorf("a queued intent should still point at flush:\n%s", out)
	}
	if n, _ := ob.Depth(); n != 1 {
		t.Fatalf("the intent must stay queued, depth = %d", n)
	}
}

// TestFlushAfterComplete_AnotherFlushDeadLetteredFirst: a concurrent flush can
// take the intent before the inline drain, which then finds an empty queue. The
// artifact is still uncommitted, so complete must still name the retry.
func TestFlushAfterComplete_AnotherFlushDeadLetteredFirst(t *testing.T) {
	repoRoot, _ := setupIgnoredWipnoteRepo(t)
	ob := redirectCommitOutbox(t)
	if err := ob.Append(completeIntent(repoRoot, "feat-ignored")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if _, err := ob.Flush(outboxCommitter, commitqueue.MaxAttempts); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	if out := flushAfterComplete(t, repoRoot, "feat-ignored"); !strings.Contains(out, "dead-letter retry feat-ignored") {
		t.Errorf("output should name the retry:\n%s", out)
	}
}

// TestFlushAfterComplete_OldDeadLetterOfCommittedArtifact: an old dead-letter
// entry is no fault once the artifact is committed, so nothing is printed.
func TestFlushAfterComplete_OldDeadLetterOfCommittedArtifact(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)
	ob := redirectCommitOutbox(t)
	if err := ob.Append(completeIntent(repoRoot, "feat-ignored")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if _, err := ob.Flush(outboxCommitter, commitqueue.MaxAttempts); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if out, err := exec.Command("git", "-C", repoRoot, "add", "-f", "--", artifactRel).CombinedOutput(); err != nil {
		t.Fatalf("git add -f: %v\n%s", err, out)
	}
	gitMustCommitInitial(t, repoRoot)

	if out := flushAfterComplete(t, repoRoot, "feat-ignored"); out != "" {
		t.Errorf("a committed artifact needs no advice:\n%s", out)
	}
}

// TestRetryAfterIgnoredStartCommitsCompletion follows the printed advice after
// both the start and the complete intent were dead-lettered. The one commit git
// gets must carry the latest transition.
func TestRetryAfterIgnoredStartCommitsCompletion(t *testing.T) {
	repoRoot, artifactRel := setupIgnoredWipnoteRepo(t)
	ob := redirectCommitOutbox(t)
	start := completeIntent(repoRoot, "feat-ignored")
	start.Message, start.Action = "wipnote: start feat-ignored", "start"
	for _, in := range []commitqueue.Intent{start, completeIntent(repoRoot, "feat-ignored")} {
		if err := ob.Append(in); err != nil {
			t.Fatalf("Append: %v", err)
		}
		if _, err := ob.Flush(outboxCommitter, commitqueue.MaxAttempts); err != nil {
			t.Fatalf("Flush: %v", err)
		}
	}

	if err := os.Remove(filepath.Join(repoRoot, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ob.RetryDeadLetter("feat-ignored"); err != nil {
		t.Fatalf("RetryDeadLetter: %v", err)
	}
	if _, err := ob.Flush(outboxCommitter, commitqueue.MaxAttempts); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	out, err := exec.Command("git", "-C", repoRoot, "log", "--format=%s", "--", artifactRel).Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "wipnote: complete feat-ignored" {
		t.Errorf("artifact history = %q, want only the completion", got)
	}
}
