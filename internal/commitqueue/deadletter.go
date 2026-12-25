package commitqueue

import (
	"maps"
	"slices"
	"time"
)

// deadletter.go implements the remediation half of the dead-letter log
// (GH#155): `flush`/`status` already surfaced a bare dead-letter depth, but
// there was no way to see WHY an intent gave up, nor any path back to
// committed besides hand-editing the NDJSON file. RetryDeadLetter and
// ClearDeadLetter give operators (and `wipnote commit-queue dead-letter
// retry|clear`) that path.

// RetryDeadLetter moves dead-lettered intents matching workItemID back onto the
// pending queue for another flush attempt. An empty workItemID matches every
// dead-lettered intent. Attempts, LastError, FailedAt, Reason, and
// DeadLetteredAt are reset so a retried intent gets a full fresh run of
// maxAttempts.
//
// Transitions of one item rewrite one file, so only the newest intent for a
// path is queued. An older one would commit the latest content under a stale
// message. requeued counts the queued intents and superseded the dropped ones.
// Both are 0 when nothing matched, which is not an error.
func (o *Outbox) RetryDeadLetter(workItemID string) (requeued, superseded int, err error) {
	err = o.withLock(func() error {
		dl, err := readIntents(o.dlPath)
		if err != nil {
			return err
		}
		var keptDL, matched []Intent
		for _, i := range dl {
			if workItemID != "" && i.WorkItemID != workItemID {
				keptDL = append(keptDL, i)
				continue
			}
			i.Attempts = 0
			i.LastError = ""
			i.FailedAt = time.Time{}
			i.Reason = ""
			i.DeadLetteredAt = time.Time{}
			matched = append(matched, i)
		}
		if len(matched) == 0 {
			return nil
		}
		pending, err := readIntents(o.path)
		if err != nil {
			return err
		}
		toRetry := newestPerRelPath(matched, pending)
		if err := o.rewrite(append(pending, toRetry...)); err != nil {
			return err
		}
		if err := atomicWriteIntents(o.dlPath, keptDL); err != nil {
			return err
		}
		requeued, superseded = len(toRetry), len(matched)-len(toRetry)
		return nil
	})
	return requeued, superseded, err
}

// newestPerRelPath takes intents oldest first and removes from each the paths
// that a later one, or any pending intent, also names. A pending intent is
// always newer, because it was queued after the others left the queue. An intent
// left with no path is dropped, and one with other paths stays for those. One
// that never named a path stays, so the next flush reports it again.
func newestPerRelPath(intents, pending []Intent) []Intent {
	taken := map[string]struct{}{}
	for _, p := range pending {
		maps.Copy(taken, intentRelPathKeys(p))
	}
	var kept []Intent
	for _, i := range slices.Backward(intents) {
		var rels []string
		for _, rel := range i.RelPaths {
			if _, ok := taken[normaliseIntentRelPath(rel)]; !ok {
				rels = append(rels, rel)
			}
		}
		maps.Copy(taken, intentRelPathKeys(i))
		if len(rels) > 0 || len(i.RelPaths) == 0 {
			i.RelPaths = rels
			kept = append(kept, i)
		}
	}
	slices.Reverse(kept)
	return kept
}

// ClearDeadLetter permanently drops dead-lettered intents matching
// workItemID (or every dead-lettered intent when workItemID is ""). This is
// destructive and unrecoverable — callers (the CLI) are responsible for
// confirming with the operator before calling it. Returns the number of
// intents dropped (0 if nothing matched — not an error).
func (o *Outbox) ClearDeadLetter(workItemID string) (int, error) {
	var n int
	err := o.withLock(func() error {
		dl, err := readIntents(o.dlPath)
		if err != nil {
			return err
		}
		var keptDL []Intent
		for _, i := range dl {
			if workItemID != "" && i.WorkItemID != workItemID {
				keptDL = append(keptDL, i)
				continue
			}
			n++
		}
		if n == 0 {
			return nil
		}
		return atomicWriteIntents(o.dlPath, keptDL)
	})
	return n, err
}

// CountDeadLetterMatches reports how many currently dead-lettered intents
// match workItemID (or the total when workItemID is "") without mutating
// anything. Used by the CLI to size a confirmation prompt before ClearDeadLetter.
func (o *Outbox) CountDeadLetterMatches(workItemID string) (int, error) {
	dl, err := o.DeadLettered()
	if err != nil {
		return 0, err
	}
	if workItemID == "" {
		return len(dl), nil
	}
	n := 0
	for _, i := range dl {
		if i.WorkItemID == workItemID {
			n++
		}
	}
	return n, nil
}
