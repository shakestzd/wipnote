package main

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// commit_queue_inline.go — draining ONE work item's own deferred artifact
// commit intents inline (GH#160, bug-3cff0f93).
//
// With defer as the default policy, `start` leaves a pending intent that
// `check --gate --work-item` then refused on, forcing every agent to spend
// extra tool calls on `commit-queue flush` at task end — and `complete` queued
// yet another intent. Both now drain the calling item's own intents inline,
// under the same outbox lock and repo-scoped git lock the flush command uses,
// leaving a stranger's backlog untouched.

// workItemIntentMatcher selects the intents that belong to workItemID.
func workItemIntentMatcher(workItemID string) func(commitqueue.Intent) bool {
	return func(i commitqueue.Intent) bool { return i.WorkItemID == workItemID }
}

// hasPendingIntentFor reports whether ob currently holds an intent for
// workItemID, so callers can skip the lock/flush cycle when there is nothing
// to do.
func hasPendingIntentFor(ob *commitqueue.Outbox, workItemID string) bool {
	pending, err := ob.Pending()
	if err != nil {
		return false
	}
	match := workItemIntentMatcher(workItemID)
	for _, i := range pending {
		if match(i) {
			return true
		}
	}
	return false
}

// flushWorkItemIntentsInline drains workItemID's own pending intents through
// the production committer. It is best-effort: any failure is reported on w
// and left for the caller's existing remediation path — it never aborts the
// gate or the completion. Returns the flush result (zero when nothing ran).
func flushWorkItemIntentsInline(ob *commitqueue.Outbox, workItemID string, w io.Writer) commitqueue.FlushResult {
	if workItemID == "" || !hasPendingIntentFor(ob, workItemID) {
		return commitqueue.FlushResult{}
	}
	res, err := ob.FlushMatching(outboxCommitter, commitqueue.MaxAttempts, workItemIntentMatcher(workItemID))
	if err != nil {
		fmt.Fprintf(w, "note: inline flush of %s's deferred artifact commit intent(s) failed: %v\n", workItemID, err)
		return res
	}
	if res.Committed > 0 {
		fmt.Fprintf(w, "flushed %d deferred artifact commit intent(s) for %s inline (no manual `wipnote commit-queue flush` needed)\n",
			res.Committed, workItemID)
	}
	for _, f := range res.Failures {
		fmt.Fprintf(w, "note: deferred artifact commit for %s still failing (attempt %d): %v\n",
			workItemID, f.Intent.Attempts, f.Err)
	}
	printIgnoredIntents(w, res.Ignored)
	return res
}

// flushOwnIntentsAfterComplete is the deferred complete path's inline drain:
// after the "complete" intent is recorded it is committed immediately so the
// outbox is left empty for this item and no agent has to spend a tool call on
// `commit-queue flush`. Non-fatal by construction.
func flushOwnIntentsAfterComplete(wipnoteDir, id string, w io.Writer) {
	repoRoot := filepath.Dir(wipnoteDir)
	ob, err := openCommitOutbox(repoRoot)
	if err != nil {
		return
	}
	res := flushWorkItemIntentsInline(ob, id, w)
	reportUncommittedCompletion(ob, id, res, w)
}

// reportUncommittedCompletion names the command that can still commit id's
// artifact when the inline drain did not. A flush only helps a queued intent. A
// dead-lettered one has left the queue and needs a retry first (GH#172).
//
// Another process may have moved the intent to dead-letter before this drain
// took the lock. So the answer comes from the queue files, not from res alone.
func reportUncommittedCompletion(ob *commitqueue.Outbox, id string, res commitqueue.FlushResult, w io.Writer) {
	if res.Committed > 0 {
		return
	}
	if hasPendingIntentFor(ob, id) {
		fmt.Fprintf(w, "artifact commit deferred by WIPNOTE_ARTIFACT_COMMIT_POLICY=defer for %s.\n  pending intent recorded; run: wipnote commit-queue flush\n", id)
		return
	}
	intent, found := newestDeadLetterFor(ob, id)
	if !found {
		return
	}
	ignored := gitIgnoredIntentError(intent.RepoRoot, intent.RelPaths) != nil
	if res.DeadLettered == 0 && !ignored && !intentArtifactDirty(intent) {
		return // an old entry: the artifact has been committed since
	}
	cause := "its commit intent moved to dead-letter"
	fix := "fix the failure that `wipnote commit-queue dead-letter list` shows"
	if ignored {
		cause = "git ignores its path, so a flush cannot commit it"
		fix = "fix the ignore rule"
	}
	fmt.Fprintf(w, "artifact for %s is saved on disk but not committed: %s.\n"+
		"  %s, then run: wipnote commit-queue dead-letter retry %s && wipnote commit-queue flush\n", id, cause, fix, id)
}

// newestDeadLetterFor returns the last intent dead-lettered for workItemID.
func newestDeadLetterFor(ob *commitqueue.Outbox, workItemID string) (commitqueue.Intent, bool) {
	dl, err := ob.DeadLettered()
	if err != nil {
		return commitqueue.Intent{}, false
	}
	match := workItemIntentMatcher(workItemID)
	for n := len(dl) - 1; n >= 0; n-- {
		if match(dl[n]) {
			return dl[n], true
		}
	}
	return commitqueue.Intent{}, false
}

// intentArtifactDirty reports whether any file the intent names is uncommitted.
func intentArtifactDirty(i commitqueue.Intent) bool {
	for _, rel := range i.RelPaths {
		if artifactPathDirty(i.RepoRoot, filepath.Join(i.RepoRoot, rel)) {
			return true
		}
	}
	return false
}
