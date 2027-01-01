package spawnqueue

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A failed start is tried again first. If the drain went on, the next request
// would start, and a later drain could start the first one before the second
// has booted.
func TestDrain_AFailedStartThatIsTriedAgainStopsTheDrain(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	add(t, q, "w2")
	s.startErr = errors.New("boom")
	s.onStart = func() {
		if len(s.started) > 0 || only2(t, q)[0].Attempts > 0 {
			s.startErr = nil
		}
	}
	ev := drain(t, q, s)
	if len(ev) != 1 || ev[0].Outcome != OutcomeFailed || len(s.started) != 0 {
		t.Fatalf("events %+v started %v", ev, s.started)
	}
}

func only2(t *testing.T, q *Queue) []Entry {
	t.Helper()
	es, err := q.List()
	if err != nil || len(es) != 2 {
		t.Fatalf("%d entries err %v", len(es), err)
	}
	return es
}

// The deadline can pass while the load guard runs, or between the saved run
// id and the start. After it nothing starts.
func TestDrain_ChecksItsDeadlineAfterTheLoadGuardAndDirectlyBeforeTheStart(t *testing.T) {
	for name, hook := range map[string]func(*fakeStarter, func()){
		"after the load guard": func(s *fakeStarter, cancel func()) { s.onGuard = cancel },
		"before the start":     func(s *fakeStarter, cancel func()) { s.onRunID = cancel },
	} {
		t.Run(name, func(t *testing.T) {
			q, s := newQueue(t), newFakeStarter()
			add(t, q, "w1")
			ctx, cancel := context.WithCancel(context.Background())
			hook(s, cancel)
			starts := 0
			s.onStart = func() { starts++ }
			if _, err := q.Drain(ctx, s); err != nil || starts != 0 || only(t, q).Attempts != 0 {
				t.Fatalf("starts %d err %v request %+v", starts, err, only(t, q).Request)
			}
		})
	}
}

// Closing a run that never booted can find a reason to stop the request, such
// as a checkout with changes. The request then stops with that reason.
func TestDrain_ACloseThatEndsTheRequestStopsItWithTheReason(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	drain(t, q, s)
	now := time.Now()
	q.Now = func() time.Time { return now.Add(BootGrace + time.Second) }
	s.closeErr, s.kind = errors.New("checkout has changes"), End
	ev := drain(t, q, s)
	if r := only(t, q); len(ev) != 1 || ev[0].Outcome != OutcomeStopped || r.State != StateStopped || r.Reason != "checkout has changes" || len(s.started) != 1 {
		t.Fatalf("events %+v request %+v started %v", ev, r.Request, s.started)
	}
}
