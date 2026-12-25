package commitqueue

import (
	"errors"
	"testing"
)

// deadLetterEach appends and dead-letters the intents one at a time, oldest first.
func deadLetterEach(t *testing.T, o *Outbox, intents ...Intent) {
	t.Helper()
	for _, i := range intents {
		if err := o.Append(i); err != nil {
			t.Fatalf("Append: %v", err)
		}
		if _, err := o.Flush(func(Intent) error { return errors.New("boom") }, 1); err != nil {
			t.Fatalf("Flush: %v", err)
		}
	}
}

func intentFor(message string, rels ...string) Intent {
	return Intent{RepoRoot: "/r", RelPaths: rels, Message: message, WorkItemID: "feat-1"}
}

// TestRetryDeadLetterQueuesNewestPerPath: an older transition must not commit
// the latest file content under its stale message.
func TestRetryDeadLetterQueuesNewestPerPath(t *testing.T) {
	o := newTestOutbox(t)
	deadLetterEach(t, o, intentFor("start", "a.html", "b.html"), intentFor("complete", "a.html"))

	requeued, superseded, err := o.RetryDeadLetter("feat-1")
	if err != nil || requeued != 2 || superseded != 0 {
		t.Fatalf("retry = %d, %d, %v, want 2, 0, nil", requeued, superseded, err)
	}
	pending, _ := o.Pending()
	if len(pending) != 2 {
		t.Fatalf("pending = %+v", pending)
	}
	if p := pending[0]; p.Message != "start" || len(p.RelPaths) != 1 || p.RelPaths[0] != "b.html" {
		t.Errorf("the older intent must keep only its own path, got %+v", p)
	}
	if p := pending[1]; p.Message != "complete" || len(p.RelPaths) != 1 || p.RelPaths[0] != "a.html" {
		t.Errorf("the newest intent must keep its path, got %+v", p)
	}
}

// TestRetryDeadLetterYieldsToPending: an intent queued since then is newer, so
// the dead-lettered one leaves the log and is not queued.
func TestRetryDeadLetterYieldsToPending(t *testing.T) {
	o := newTestOutbox(t)
	deadLetterEach(t, o, intentFor("start", "a.html"))
	if err := o.Append(intentFor("complete", "a.html")); err != nil {
		t.Fatal(err)
	}

	requeued, superseded, err := o.RetryDeadLetter("feat-1")
	if err != nil || requeued != 0 || superseded != 1 {
		t.Fatalf("retry = %d, %d, %v, want 0, 1, nil", requeued, superseded, err)
	}
	pending, _ := o.Pending()
	if len(pending) != 1 || pending[0].Message != "complete" {
		t.Errorf("pending = %+v, want only the completion", pending)
	}
	if n, _ := o.DeadLetterDepth(); n != 0 {
		t.Errorf("dead-letter depth = %d, want 0", n)
	}
}
