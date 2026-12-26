package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// commitOutboxPath returns the absolute path to the per-repo commit outbox.
// It lives in wipnote's per-user cache directory — the SAME directory that
// holds the SQLite read-index and the git-mutation lock — NOT inside .wipnote/
// (an outbox inside .wipnote/ would itself need committing: recursion). It is a
// package-level seam so tests can redirect it without touching the real cache.
var commitOutboxPath = func(repoRoot string) (string, error) {
	return projectRuntimeCachePath(repoRoot, "commit-outbox", "commit-outbox.ndjson")
}

// openCommitOutbox resolves the outbox for repoRoot.
func openCommitOutbox(repoRoot string) (*commitqueue.Outbox, error) {
	path, err := commitOutboxPath(repoRoot)
	if err != nil {
		return nil, err
	}
	return commitqueue.NewOutbox(path), nil
}

// recordCommitIntent appends a pending artifact-commit intent to the outbox
// AFTER the canonical .wipnote write has already completed. This is the
// producer half of the outbox model: it never touches git. Callers that want
// the durable alternative to direct autocommit record an intent here; the
// serialized `wipnote commit-queue flush` later drains it.
func recordCommitIntent(repoRoot string, relPaths []string, message, workItemID, action string) error {
	if err := appendCommitIntent(repoRoot, relPaths, message, workItemID, action); err != nil {
		return err
	}
	// GH#172: say at enqueue time when the path can never be committed
	// because git ignores it, instead of letting the intent retry blind.
	warnIfIntentPathsIgnored(stderr, repoRoot, relPaths)
	return nil
}

// commitIntentLight is set by the SessionEnd hook process. Claude Code gives
// that hook 1.5s, and each git spawn on a slow mount costs a visible slice of
// it, so in that process the ledger commit intents are enqueued with no git
// call at all (no rev-parse --git-dir, no check-ignore). `wipnote commit-queue
// flush` does the git work: outboxCommitter checks isGitRepo and classifies an
// ignored path itself.
var commitIntentLight atomic.Bool

// enqueueLedgerCommitIntent records a canonical ledger file for the deferred
// commit. In the SessionEnd hook (commitIntentLight) it never calls git; in every
// other process it keeps the isGitRepo and check-ignore guards.
func enqueueLedgerCommitIntent(wipnoteDir, relPath, msg, action, label string) error {
	return enqueueLedgerCommitIntents(wipnoteDir, []string{relPath}, msg, action, label)
}

// enqueueLedgerCommitIntents records files that must be committed together as
// one intent.
func enqueueLedgerCommitIntents(wipnoteDir string, relPaths []string, msg, action, label string) error {
	repoRoot := filepath.Dir(wipnoteDir)
	if commitIntentLight.Load() {
		if skipWipnoteGitMutationPath(wipnoteDir, label) {
			return nil
		}
		return appendCommitIntent(repoRoot, relPaths, msg, "", action)
	}
	if skipWipnoteGitMutation(wipnoteDir, label) {
		return nil
	}
	return recordCommitIntent(repoRoot, relPaths, msg, "", action)
}

// appendCommitIntent is the git-free half of recordCommitIntent.
func appendCommitIntent(repoRoot string, relPaths []string, message, workItemID, action string) error {
	ob, err := openCommitOutbox(repoRoot)
	if err != nil {
		return err
	}
	return ob.AppendCoalescingByRelPath(commitqueue.Intent{
		RepoRoot:   repoRoot,
		RelPaths:   relPaths,
		Message:    message,
		WorkItemID: workItemID,
		Action:     action,
	})
}

// outboxCommitter is the production Committer: it stages and commits the
// intent's artifact paths under the repo-scoped advisory lock via
// runGitMutationBatch, so the serialized flush never collides with any other wipnote
// git writer. It is idempotent: a commit that fails because the artifact is
// already committed is a success, so an interrupted flush re-runs safely.
//
// nil means the paths are committed AND clean, with one exception: a folder with
// no repository has nothing to commit, so its intent drains as a success. The
// answers come from git's state, never from its output (see git_path_state.go).
func outboxCommitter(i commitqueue.Intent) error {
	if err := i.Validate(); err != nil {
		return err
	}
	if !isGitRepo(i.RepoRoot) {
		// Non-git project: nothing to commit. Treat as success so the intent
		// drains rather than poisoning the queue. A repo that is there but that
		// git will not read (broken gitdir link, dubious ownership) is a
		// failure: draining it would lose the commit without a word.
		if gitEntryMayExist(i.RepoRoot) {
			return fmt.Errorf("commit-queue: git cannot read the repository at %s", i.RepoRoot)
		}
		return nil
	}
	if err := lostCard(i.RepoRoot, i.RelPaths); err != nil {
		return fmt.Errorf("commit-queue: %w", err)
	}
	var cmds [][]string
	stage, commit := commitPathspecs(i.RepoRoot, i.RelPaths)
	if len(stage) > 0 {
		cmds = append(cmds, addArgs(stage))
	}
	if len(commit) > 0 {
		cmds = append(cmds, commitArgs(i.Message, commit))
	}

	// Run add+commit under ONE advisory-lock acquisition so no other wipnote git
	// mutation can interleave between staging and committing this artifact
	// (roborev finding on feat-76504033). On error, out is the failing command's
	// combined output.
	out, err := runGitMutationBatch(i.RepoRoot, cmds...)
	failure := commitFailure(i.RepoRoot, out, err, i.RelPaths...)
	if failure == nil {
		return nil
	}
	// GH#172: a path git ignores is a misconfiguration, not a poison
	// commit — classify it so the flush neither counts nor dead-letters it.
	if ignErr := gitIgnoredIntentError(i.RepoRoot, i.RelPaths); ignErr != nil {
		return ignErr
	}
	return fmt.Errorf("commit-queue: %w", failure)
}

// commitQueueCmd is the "wipnote commit-queue" command group. The MVP exposes
// flush (drain) and status (depths) subcommands. A daemon/hook driver is an
// explicit follow-up, not part of this MVP.
func commitQueueCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "commit-queue",
		Short: "Serialized outbox for wipnote artifact commits",
		Long: `Durable, FIFO outbox of pending wipnote artifact commits.

Canonical .wipnote writes complete first; a commit intent is then recorded in a
per-user cache file (never inside .wipnote/). A single serialized committer
drains the outbox under the repo-scoped advisory git lock, so no agent is on the
git hot path. Failed intents are retried; an intent that fails repeatedly is
moved to a dead-letter log so one poison commit cannot freeze the queue.`,
	}
	cmd.AddCommand(commitQueueFlushCmd())
	cmd.AddCommand(commitQueueStatusCmd())
	cmd.AddCommand(commitQueueDeadLetterCmd())
	return cmd
}

// deadLetterWarningLine formats the loud, actionable line printed by flush
// and status whenever the dead-letter depth is non-zero (GH#155) — a bare
// count previously gave no indication anything was remediable.
func deadLetterWarningLine(dlDepth int) string {
	return fmt.Sprintf(
		"WARNING: %d commit-queue intent(s) stuck in dead-letter — inspect with "+
			"'wipnote commit-queue dead-letter list', then 'retry' or 'clear'.\n",
		dlDepth)
}

func commitQueueFlushCmd() *cobra.Command {
	var maxAttempts int
	cmd := &cobra.Command{
		Use:   "flush",
		Short: "Drain the commit outbox in FIFO order",
		RunE: func(cmd *cobra.Command, _ []string) error {
			repoRoot, err := resolveProjectRoot()
			if err != nil {
				return err
			}
			ob, err := openCommitOutbox(repoRoot)
			if err != nil {
				return err
			}
			res, err := ob.Flush(outboxCommitter, maxAttempts)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(),
				"commit-queue flush: committed=%d failed=%d dead-lettered=%d ignored=%d remaining=%d dead-letter-depth=%d\n",
				res.Committed, res.Failed, res.DeadLettered, len(res.Ignored), res.RemainingDepth, res.DeadLetterDepth)
			printFailedIntents(cmd.OutOrStdout(), res.Failures)
			printIgnoredIntents(cmd.OutOrStdout(), res.Ignored)
			printUncommittedStoreFiles(cmd.OutOrStdout(), ob, repoRoot)
			if res.DeadLetterDepth > 0 {
				fmt.Fprint(cmd.OutOrStdout(), deadLetterWarningLine(res.DeadLetterDepth))
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&maxAttempts, "max-attempts", commitqueue.MaxAttempts,
		"consecutive failures before an intent is dead-lettered")
	return cmd
}

// printIgnoredIntents prints one line per intent whose artifact path git
// ignores (GH#172). These are left queued untouched by the flush, so without
// this line the operator would only see "remaining=N" with no cause.
func printIgnoredIntents(w io.Writer, ignored []commitqueue.IntentFailure) {
	for _, f := range ignored {
		label := f.Intent.WorkItemID
		if label == "" {
			label = strings.Join(f.Intent.RelPaths, ", ")
		}
		fmt.Fprintf(w, "  ignored by git, moved to dead-letter (clear with `wipnote commit-queue dead-letter clear`): %s: %v\n", label, f.Err)
	}
}

// printFailedIntents prints one line per intent whose commit failed this pass
// (GH#174) — retained under MaxAttempts and dead-lettered alike — so
// "failed=N dead-lettered=M" is never a bare count with no cause. Without
// this an operator (or an agent hitting a red gate) had to go dig the reason
// out of the dead-letter log by hand, or wait for MaxAttempts consecutive
// silent failures before seeing anything at all.
func printFailedIntents(w io.Writer, failures []commitqueue.IntentFailure) {
	for _, f := range failures {
		label := f.Intent.WorkItemID
		if label == "" {
			label = strings.Join(f.Intent.RelPaths, ", ")
		}
		fmt.Fprintf(w, "  failed (attempt %d): %s: %v\n", f.Intent.Attempts, label, f.Err)
	}
}

func commitQueueStatusCmd() *cobra.Command {
	var verbose bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show outbox and dead-letter depths",
		RunE: func(cmd *cobra.Command, _ []string) error {
			repoRoot, err := resolveProjectRoot()
			if err != nil {
				return err
			}
			ob, err := openCommitOutbox(repoRoot)
			if err != nil {
				return err
			}
			pending, err := ob.Pending()
			if err != nil {
				return err
			}
			dlDepth, err := ob.DeadLetterDepth()
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(),
				"commit-queue: pending=%d dead-letter=%d\n  outbox: %s\n",
				len(pending), dlDepth, ob.Path())
			if verbose {
				printPendingIntentsVerbose(cmd.OutOrStdout(), pending)
			}
			if dlDepth > 0 {
				fmt.Fprint(cmd.OutOrStdout(), deadLetterWarningLine(dlDepth))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&verbose, "verbose", false,
		"list each pending intent with its attempt count and last error (GH#174)")
	return cmd
}

// printPendingIntentsVerbose lists every pending intent with its attempts and
// last failure (GH#174), so `status --verbose` can explain a queue that is
// non-empty but not yet dead-lettered — the window #174 reported as
// diagnosable only by hand-editing the outbox NDJSON.
func printPendingIntentsVerbose(w io.Writer, pending []commitqueue.Intent) {
	if len(pending) == 0 {
		return
	}
	for _, i := range pending {
		label := i.WorkItemID
		if label == "" {
			label = strings.Join(i.RelPaths, ", ")
		}
		if i.LastError == "" {
			fmt.Fprintf(w, "  %s: attempts=%d (no failures yet)\n", label, i.Attempts)
			continue
		}
		fmt.Fprintf(w, "  %s: attempts=%d last_error=%q failed_at=%s\n",
			label, i.Attempts, i.LastError, i.FailedAt.Format(time.RFC3339))
	}
}
