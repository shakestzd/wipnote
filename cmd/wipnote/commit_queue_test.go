package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// TestRecordCommitIntentAppendsAfterCanonicalWrite verifies the producer half
// of the outbox model: recording an intent appends to the outbox without
// touching git. The outbox path seam is redirected to a temp dir.
func TestRecordCommitIntentAppendsAfterCanonicalWrite(t *testing.T) {
	tmp := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) {
		return filepath.Join(tmp, "commit-outbox.ndjson"), nil
	}
	t.Cleanup(func() { commitOutboxPath = orig })

	if err := recordCommitIntent("/repo",
		[]string{".wipnote/features/feat-1.html"},
		"wipnote: complete feat-1", "feat-1", "complete"); err != nil {
		t.Fatalf("recordCommitIntent: %v", err)
	}

	ob, err := openCommitOutbox("/repo")
	if err != nil {
		t.Fatalf("openCommitOutbox: %v", err)
	}
	pending, err := ob.Pending()
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending intent, got %d", len(pending))
	}
	if pending[0].WorkItemID != "feat-1" || pending[0].Message != "wipnote: complete feat-1" {
		t.Fatalf("intent fields wrong: %+v", pending[0])
	}
}

// TestOutboxCommitterIsIdempotentForNonGit ensures the production committer
// treats a non-git repo root as a benign no-op (success) so it does not poison
// the queue.
func TestOutboxCommitterIsIdempotentForNonGit(t *testing.T) {
	// t.TempDir() is not a git repo.
	intent := commitqueue.Intent{
		RepoRoot: t.TempDir(),
		RelPaths: []string{".wipnote/features/feat-1.html"},
		Message:  "wipnote: complete feat-1",
	}
	if err := outboxCommitter(intent); err != nil {
		t.Fatalf("outboxCommitter on non-git root should be a no-op, got: %v", err)
	}
}

func TestOutboxCommitterRejectsInvalidIntentBeforeGit(t *testing.T) {
	intent := commitqueue.Intent{
		RepoRoot: t.TempDir(),
		RelPaths: []string{"."},
		Message:  "wipnote: complete feat-1",
	}
	if err := outboxCommitter(intent); err == nil {
		t.Fatal("outboxCommitter should reject invalid intents before constructing git pathspecs")
	}
}

// runCommitQueueFlushCmd executes `commit-queue flush` with the given args
// and returns captured stdout plus any error.
func runCommitQueueFlushCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	cmd := commitQueueFlushCmd()
	cmd.SetOut(&buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

// runCommitQueueStatusCmd executes `commit-queue status` with the given args
// and returns captured stdout plus any error.
func runCommitQueueStatusCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	cmd := commitQueueStatusCmd()
	cmd.SetOut(&buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

// TestCommitQueueFlush_PrintsPerIntentFailure pins GH#174 step 2: an intent
// that fails but stays under MaxAttempts (so `flush` reports failed=1, not
// dead-lettered=1) must still print WHY, not just the bare count.
func TestCommitQueueFlush_PrintsPerIntentFailure(t *testing.T) {
	repoRoot := setupWorktreeGitRepo(t)
	tmp := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) {
		return filepath.Join(tmp, "commit-outbox.ndjson"), nil
	}
	t.Cleanup(func() { commitOutboxPath = orig })
	origProjectDir := projectDirFlag
	projectDirFlag = repoRoot
	t.Cleanup(func() { projectDirFlag = origProjectDir })

	ob, err := openCommitOutbox(repoRoot)
	if err != nil {
		t.Fatalf("openCommitOutbox: %v", err)
	}
	// A missing artifact file: git add fails, the intent stays under
	// MaxAttempts (default 5), so it is "failed" this pass, not dead-lettered.
	if err := ob.Append(commitqueue.Intent{
		RepoRoot:   repoRoot,
		RelPaths:   []string{".wipnote/features/feat-missing.html"},
		Message:    "wipnote: complete feat-missing",
		WorkItemID: "feat-missing",
		Action:     "complete",
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	out, err := runCommitQueueFlushCmd(t)
	if err != nil {
		t.Fatalf("commit-queue flush: %v", err)
	}
	if !strings.Contains(out, "failed=1") {
		t.Fatalf("expected failed=1 in summary, got: %q", out)
	}
	if !strings.Contains(out, "failed (attempt 1): feat-missing:") {
		t.Fatalf("expected a per-intent failure line naming feat-missing, got: %q", out)
	}
}

// TestCommitQueueStatusVerbose_ListsAttemptsAndLastError pins GH#174 step 3:
// `status --verbose` must list each pending intent with its attempt count and
// last recorded error, not just the bare depth `status` already prints.
func TestCommitQueueStatusVerbose_ListsAttemptsAndLastError(t *testing.T) {
	tmp := t.TempDir()
	orig := commitOutboxPath
	commitOutboxPath = func(string) (string, error) {
		return filepath.Join(tmp, "commit-outbox.ndjson"), nil
	}
	t.Cleanup(func() { commitOutboxPath = orig })

	repoRoot := t.TempDir()
	ob, err := openCommitOutbox(repoRoot)
	if err != nil {
		t.Fatalf("openCommitOutbox: %v", err)
	}
	_ = ob.Append(commitqueue.Intent{
		RepoRoot:   repoRoot,
		RelPaths:   []string{".wipnote/features/feat-flaky.html"},
		Message:    "wipnote: complete feat-flaky",
		WorkItemID: "feat-flaky",
	})
	if _, err := ob.Flush(func(commitqueue.Intent) error {
		return fmt.Errorf("index locked")
	}, 5); err != nil {
		t.Fatalf("seed flush: %v", err)
	}

	// Plain status: no per-intent detail.
	plain, err := runCommitQueueStatusCmd(t)
	if err != nil {
		t.Fatalf("commit-queue status: %v", err)
	}
	if strings.Contains(plain, "index locked") {
		t.Fatalf("plain status must not leak per-intent detail, got: %q", plain)
	}

	verbose, err := runCommitQueueStatusCmd(t, "--verbose")
	if err != nil {
		t.Fatalf("commit-queue status --verbose: %v", err)
	}
	if !strings.Contains(verbose, "feat-flaky: attempts=1") || !strings.Contains(verbose, "index locked") {
		t.Fatalf("expected verbose status to show attempts and last error, got: %q", verbose)
	}
}

// setupFlushRepo builds a real git repo with a store, a temp outbox, and the
// flush command pointed at both. The repo is under /tmp because the committer
// refuses paths inside the project's own test scratch directories.
func setupFlushRepo(t *testing.T) (repoRoot string, ob *commitqueue.Outbox) {
	t.Helper()
	tmpDir, err := os.MkdirTemp("/tmp", "wipnote-flush-*")
	if err != nil {
		t.Fatalf("MkdirTemp /tmp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tmpDir) })
	repoRoot = setupWorktreeGitRepoIn(t, tmpDir)
	gitMustCommitInitial(t, repoRoot)
	isolateProjectDir(t, repoRoot)
	t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "defer")

	outbox := filepath.Join(t.TempDir(), "commit-outbox.ndjson")
	origPath, origDir := commitOutboxPath, projectDirFlag
	commitOutboxPath = func(string) (string, error) { return outbox, nil }
	projectDirFlag = repoRoot
	t.Cleanup(func() { commitOutboxPath, projectDirFlag = origPath, origDir })
	return repoRoot, commitqueue.NewOutbox(outbox)
}

// writeStoreFile writes content to a repo-relative path.
func writeStoreFile(t *testing.T, repoRoot, rel, content string) {
	t.Helper()
	abs := filepath.Join(repoRoot, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// queueFeature writes a feature artifact and queues its intent.
func queueFeature(t *testing.T, ob *commitqueue.Outbox, repoRoot, id string) string {
	t.Helper()
	rel := ".wipnote/features/" + id + ".html"
	writeStoreFile(t, repoRoot, rel, `<article id="`+id+`"></article>`)
	if err := ob.Append(commitqueue.Intent{
		RepoRoot: repoRoot, RelPaths: []string{rel}, Message: "wipnote: start " + id, WorkItemID: id, Action: "start",
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	return rel
}

func gitStatusOf(t *testing.T, repoRoot, rel string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repoRoot, "status", "--porcelain", "--untracked-files=all", "--", rel).Output()
	if err != nil {
		t.Fatalf("git status: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func installHook(t *testing.T, repoRoot, name, body string) {
	t.Helper()
	hooks := filepath.Join(repoRoot, ".git", "hooks")
	path := filepath.Join(hooks, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A repo setting wins over a core.hooksPath from the user's global config,
	// which would make git skip this hook.
	if out, err := exec.Command("git", "-C", repoRoot, "config", "core.hooksPath", hooks).CombinedOutput(); err != nil {
		t.Fatalf("git config: %v\n%s", err, out)
	}
}

// TestFlush_HookRejectionThatSaysNothingToCommit: the committer read a rejected
// commit as "already committed" when the hook's own output held those words,
// so the intent was dropped and counted as committed.
func TestFlush_HookRejectionThatSaysNothingToCommit(t *testing.T) {
	repoRoot, ob := setupFlushRepo(t)
	queueFeature(t, ob, repoRoot, "feat-hook")
	installHook(t, repoRoot, "pre-commit", `echo "lint: nothing to commit until this passes"; exit 1`)

	out, err := runCommitQueueFlushCmd(t)
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	if !strings.Contains(out, "committed=0 failed=1") || !strings.Contains(out, "feat-hook: ") {
		t.Errorf("a rejected commit must be reported as failed and name its item:\n%s", out)
	}
	if n, _ := ob.Depth(); n != 1 {
		t.Errorf("the intent must stay queued, depth = %d", n)
	}
}

// TestFlush_FileDirtyAfterItsCommit: the commit lands but the file has changed
// again, so "committed" would not describe the tree.
func TestFlush_FileDirtyAfterItsCommit(t *testing.T) {
	repoRoot, ob := setupFlushRepo(t)
	rel := queueFeature(t, ob, repoRoot, "feat-again")
	installHook(t, repoRoot, "post-commit", `echo "<!-- later -->" >> `+rel)

	out, err := runCommitQueueFlushCmd(t)
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	if !strings.Contains(out, "committed=0 failed=1") || !strings.Contains(out, "still has uncommitted changes") {
		t.Errorf("a file left dirty must not be counted as committed:\n%s", out)
	}
	if n, _ := ob.Depth(); n != 1 {
		t.Errorf("the intent must stay queued, depth = %d", n)
	}
}

// TestFlush_AlreadyCommittedIsStillSuccess keeps the interrupted-flush rerun
// idempotent, also while an unrelated file is dirty.
func TestFlush_AlreadyCommittedIsStillSuccess(t *testing.T) {
	repoRoot, ob := setupFlushRepo(t)
	rel := queueFeature(t, ob, repoRoot, "feat-twice")
	for _, args := range [][]string{{"add", "--", rel}, {"commit", "-qm", "landed", "--", rel}} {
		if out, err := exec.Command("git", append([]string{"-C", repoRoot}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	writeStoreFile(t, repoRoot, "unrelated.txt", "wip")

	out, err := runCommitQueueFlushCmd(t)
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	if !strings.Contains(out, "committed=1 failed=0") {
		t.Errorf("an already committed file is a success:\n%s", out)
	}
	if st := gitStatusOf(t, repoRoot, "unrelated.txt"); st != "?? unrelated.txt" {
		t.Errorf("flush touched an unrelated file: %q", st)
	}
}

// TestFlush_UnreadableRepoKeepsIntent: git refusing to read an existing repo is
// not the same as having no repo. Only the second may drain the intent.
func TestFlush_UnreadableRepoKeepsIntent(t *testing.T) {
	top := t.TempDir()
	writeStoreFile(t, top, ".git", "gitdir: /nonexistent/wipnote-test\n")
	writeStoreFile(t, top, "app/README.md", "a project below the top of its repo")
	for _, root := range []string{top, filepath.Join(top, "app")} {
		err := outboxCommitter(commitqueue.Intent{
			RepoRoot: root, RelPaths: []string{".wipnote/features/feat-1.html"}, Message: "wipnote: start feat-1",
		})
		if err == nil {
			t.Errorf("%s: an unreadable repo must not be reported as a finished commit", root)
		}
	}
}

// TestFlush_NamesUncommittedFilesWithoutIntent: flush says which store files
// it did not commit, and commits none of them.
func TestFlush_NamesUncommittedFilesWithoutIntent(t *testing.T) {
	repoRoot, ob := setupFlushRepo(t)
	queueFeature(t, ob, repoRoot, "feat-mine")
	const stranger = ".wipnote/tracks/trk-stranger.html"
	writeStoreFile(t, repoRoot, stranger, "<article></article>")
	writeStoreFile(t, repoRoot, ".wipnote/sessions/sess-1/events.txt", "telemetry")
	writeStoreFile(t, repoRoot, ".wipnote/features/feat-mine.html.lock", "")

	out, err := runCommitQueueFlushCmd(t)
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	if !strings.Contains(out, "1 .wipnote file(s)") || !strings.Contains(out, stranger) {
		t.Errorf("flush should name the file no intent covers:\n%s", out)
	}
	for _, noise := range []string{"events.txt", ".lock"} {
		if strings.Contains(out, noise) {
			t.Errorf("runtime file %q is not store content:\n%s", noise, out)
		}
	}
	if st := gitStatusOf(t, repoRoot, stranger); st != "?? "+stranger {
		t.Errorf("flush must leave another writer's file alone, status %q", st)
	}

	// Once nothing is left over, the note goes away.
	if err := os.Remove(filepath.Join(repoRoot, stranger)); err != nil {
		t.Fatal(err)
	}
	if out, _ := runCommitQueueFlushCmd(t); strings.Contains(out, ".wipnote file(s)") {
		t.Errorf("a clean store needs no note:\n%s", out)
	}
}

// TestUncommittedStoreFiles_ProjectInSubdirectory: git prints paths from the
// top of the repo, which is above a project kept in a subdirectory.
func TestUncommittedStoreFiles_ProjectInSubdirectory(t *testing.T) {
	repoRoot, _ := setupFlushRepo(t)
	writeStoreFile(t, repoRoot, "app/.wipnote/bugs/bug-1.html", "<article></article>")
	got, err := uncommittedStoreFiles(filepath.Join(repoRoot, "app"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != ".wipnote/bugs/bug-1.html" {
		t.Fatalf("got %v, want the project-relative path", got)
	}
}

// A path in an intent is a file name. One that looks like a pattern must not
// bring another file into its commit.
func TestOutboxCommitter_TakesAPathLiterally(t *testing.T) {
	repoRoot, _ := setupFlushRepo(t)
	const odd, other = ".wipnote/bugs/*.html", ".wipnote/bugs/bug-other.html"
	writeStoreFile(t, repoRoot, odd, "one")
	writeStoreFile(t, repoRoot, other, "one")
	gitCommitPaths(t, repoRoot, ".wipnote/bugs")
	writeStoreFile(t, repoRoot, odd, "two")
	writeStoreFile(t, repoRoot, other, "two")
	if err := outboxCommitter(commitqueue.Intent{RepoRoot: repoRoot, RelPaths: []string{odd}, Message: "m"}); err != nil {
		t.Fatal(err)
	}
	if st := gitStatusOf(t, repoRoot, other); st == "" {
		t.Error("the other file was committed too")
	}
}
