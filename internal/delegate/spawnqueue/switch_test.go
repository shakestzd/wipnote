package spawnqueue

import (
	"context"
	"github.com/shakestzd/wipnote/core/sessionmove"
	"path/filepath"
	"testing"
	"time"

	queue "github.com/shakestzd/wipnote/core/spawnqueue"
)

type ownedStarter struct {
	*fakeStarter
	owner string
}

func (s *ownedStarter) Start(ctx context.Context, r Request) error {
	s.owner = r.Spec.CallerSession
	return s.fakeStarter.Start(ctx, r)
}

func TestOwnershipQueuedStart(t *testing.T) {
	q := newQueue(t)
	if _, err := q.Add(Spec{Name: "w1", CallerSession: "old", WorkItem: "item"}); err != nil {
		t.Fatal(err)
	}
	s := &ownedStarter{fakeStarter: newFakeStarter()}
	for range 2 {
		if err := queue.SwitchCaller(q.Path(), "old", "fresh", "transfer"); err != nil {
			t.Fatal(err)
		}
		if _, err := q.Drain(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if s.owner != "fresh" || len(s.started) != 1 {
		t.Fatalf("started %v for %s", s.started, s.owner)
	}
}

func TestOwnershipDrainAfterIntent(t *testing.T) {
	dir := t.TempDir()
	q := New(filepath.Join(dir, "delegate"))
	if _, err := q.Add(Spec{Name: "w1", CallerSession: "old", WorkItem: "item"}); err != nil {
		t.Fatal(err)
	}
	if err := sessionmove.Save(dir, sessionmove.Move{ID: "switch", From: "old", To: "fresh", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	s := &ownedStarter{fakeStarter: newFakeStarter()}
	if _, err := q.Drain(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if s.owner != "fresh" || only(t, q).SwitchID != "switch" {
		t.Fatalf("launched for %s", s.owner)
	}
}
