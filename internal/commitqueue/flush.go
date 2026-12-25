package commitqueue

import (
	"errors"
	"time"
)

// ErrPathIgnored is the sentinel a Committer wraps when an intent's artifact
// path is ignored by git (a repo-level `.wipnote/` rule, for example — GH#172).
// Such an intent is not poison: it is a correct intent against a repository
// configured to refuse it. flushLocked therefore dead-letters it on the first
// attempt (GH#320) with the cause as the reason, and reports it per intent.
var ErrPathIgnored = errors.New("commitqueue: artifact path is ignored by git")

// IntentFailure pairs an intent with the error its commit attempt produced,
// so callers can print one actionable line per intent.
type IntentFailure struct {
	Intent Intent
	Err    error
}

// Committer performs the actual git commit for one intent. It returns nil when
// git holds the intent's paths, including when an earlier run committed them. It
// also returns nil when there is no repository to commit to. A real failure
// (locked index, hook rejection, etc.) is a non-nil error. Production
// wires this to a func that calls runGitMutationBatch under the repo-scoped advisory
// lock; tests inject a stub so they never touch real git.
//
// The committer MUST be idempotent: because flush rewrites the outbox only
// AFTER a commit is confirmed, an interrupted flush re-runs the committer for
// intents whose commit already landed. The underlying artifact commit treats an
// already-committed file as a no-op, so re-running is safe.
type Committer func(Intent) error

// Clock returns the current time. Injectable so tests get deterministic timing
// without a real clock.
type Clock func() time.Time

// FlushResult summarizes one drain pass.
type FlushResult struct {
	Committed       int // intents removed as done: committed, or no repository to commit to
	Failed          int // intents that failed this pass but stay queued (under MaxAttempts)
	DeadLettered    int // intents moved to the dead-letter log this pass
	RemainingDepth  int // pending intents still queued after this pass
	DeadLetterDepth int // total dead-lettered intents after this pass

	// Ignored lists intents whose commit was refused because git ignores
	// their artifact path (ErrPathIgnored). Retrying cannot help, so each is
	// dead-lettered on the first attempt (GH#172, GH#320).
	Ignored []IntentFailure
	// Failures lists every counted failure this pass (retained AND
	// dead-lettered), so callers can print one cause per intent.
	Failures []IntentFailure
}

// Flush drains the outbox in FIFO order, committing each intent via commit.
//
// Ordering & atomicity:
//   - Intents are processed oldest-first.
//   - An intent is removed from the pending file ONLY after its commit is
//     confirmed (commit returned nil) — so a crash before the rewrite re-flushes
//     it, relying on commit idempotency to avoid double-commit harm.
//   - On commit failure the intent's Attempts is incremented and it stays
//     queued. Once Attempts reaches maxAttempts it is moved to the dead-letter
//     log and removed from pending, so one poison intent never freezes the
//     ordered queue — subsequent intents are still attempted in the same pass.
//
// The whole pending file is rewritten once at the end with exactly the intents
// that should remain (failed-but-under-threshold, in original order). This
// keeps the rewrite a single atomic rename rather than one-per-intent.
//
// maxAttempts <= 0 falls back to the package default MaxAttempts.
func (o *Outbox) Flush(commit Committer, maxAttempts int) (FlushResult, error) {
	return o.FlushMatching(commit, maxAttempts, nil)
}

// FlushMatching is Flush restricted to the intents for which match returns
// true; every other intent is left queued untouched, in its original
// position. A nil match drains everything. It exists so a caller that owns
// one work item (`check --gate --work-item`, `complete`) can drain that
// item's own intents inline without touching a stranger's backlog (GH#160).
func (o *Outbox) FlushMatching(commit Committer, maxAttempts int, match func(Intent) bool) (FlushResult, error) {
	if maxAttempts <= 0 {
		maxAttempts = MaxAttempts
	}
	// Hold the cross-operation lock across the ENTIRE snapshot-process-rewrite
	// cycle so a concurrent Append (or a second Flush) cannot have its intent
	// dropped by the stale-snapshot rewrite (roborev finding on feat-76504033).
	var res FlushResult
	err := o.withLock(func() error { return o.flushLocked(commit, maxAttempts, match, &res) })
	return res, err
}

// flushLocked is the drain body; callers MUST hold o.withLock. It is split out
// of Flush only so the locking is expressed once at the boundary.
func (o *Outbox) flushLocked(commit Committer, maxAttempts int, match func(Intent) bool, res *FlushResult) error {
	pending, err := o.Pending()
	if err != nil {
		return err
	}

	var remaining []Intent

	for idx, intent := range pending {
		if match != nil && !match(intent) {
			remaining = append(remaining, intent) // out of scope: keep as-is
			continue
		}
		if err := intent.Validate(); err != nil {
			intent.Attempts = maxAttempts
			intent.Reason = err.Error()
			intent.DeadLetteredAt = time.Now().UTC()
			if dlErr := o.appendDeadLetter(intent); dlErr != nil {
				remaining = append(remaining, intent)
				remaining = append(remaining, pending[idx+1:]...)
				_ = o.rewrite(remaining)
				return dlErr
			}
			res.DeadLettered++
			continue
		}
		commitErr := commit(intent)
		if commitErr == nil {
			res.Committed++
			continue
		}
		if errors.Is(commitErr, ErrPathIgnored) {
			// The path can never be committed in this repo (GH#320): leave
			// the queue through the dead-letter log on the first attempt so
			// it is not retried and `dead-letter clear` can drop it.
			intent.Attempts = maxAttempts
			intent.Reason = commitErr.Error()
			intent.DeadLetteredAt = time.Now().UTC()
			if dlErr := o.appendDeadLetter(intent); dlErr != nil {
				remaining = append(remaining, intent)
				remaining = append(remaining, pending[idx+1:]...)
				_ = o.rewrite(remaining)
				return dlErr
			}
			res.DeadLettered++
			res.Ignored = append(res.Ignored, IntentFailure{Intent: intent, Err: commitErr})
			continue
		}
		// Commit failed: count the attempt and persist why (GH#174) — this
		// runs on EVERY failure, not just the one that finally dead-letters,
		// so an intent still under MaxAttempts also carries a diagnosable
		// cause instead of a bare, silent Attempts count.
		intent.Attempts++
		intent.LastError = commitErr.Error()
		intent.FailedAt = time.Now().UTC()
		res.Failures = append(res.Failures, IntentFailure{Intent: intent, Err: commitErr})
		if intent.Attempts >= maxAttempts {
			// Capture why the commit kept failing so dead-letter list has
			// something more useful than a bare count (GH#155).
			intent.Reason = commitErr.Error()
			intent.DeadLetteredAt = time.Now().UTC()
			if dlErr := o.appendDeadLetter(intent); dlErr != nil {
				// Could not dead-letter: don't lose data. Keep this intent and
				// every intent we have not yet processed, persist, and abort so
				// the operator sees the underlying error.
				remaining = append(remaining, intent)
				remaining = append(remaining, pending[idx+1:]...)
				_ = o.rewrite(remaining)
				return dlErr
			}
			res.DeadLettered++
			continue // dropped from pending; queue keeps draining
		}
		res.Failed++
		remaining = append(remaining, intent)
	}

	if err := o.rewrite(remaining); err != nil {
		return err
	}

	res.RemainingDepth = len(remaining)
	if dlDepth, dErr := o.DeadLetterDepth(); dErr == nil {
		res.DeadLetterDepth = dlDepth
	}
	return nil
}
