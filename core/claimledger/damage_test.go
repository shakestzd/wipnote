package claimledger

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// A session writes again after the archive selected its shard.
func TestArchiveKeepsRowsWrittenAfterSelection(t *testing.T) {
	s := testStore(t)
	old := time.Now().Add(-48 * time.Hour)
	for _, root := range []string{"resumed", "idle"} {
		mustOpen(t, s, root, root, "root", root+"-item", old)
		if _, err := s.Close(root, root, "root", root+"-item", OutcomeReleased, old.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	var made []string
	live := func(root string) bool {
		for range 3 {
			if root != "resumed" {
				break
			}
			made = append(made, mustOpen(t, s, root, root, "root", "resumed-item", time.Now()).ID)
			if _, err := s.Close(root, root, "root", "resumed-item", OutcomeReleased, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		return false
	}
	res, err := s.Archive(time.Now().Add(-time.Hour), live, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].RootSessionID != "idle" || res.Episodes != 1 {
		t.Errorf("archived %+v, want only the idle session", res)
	}
	all, err := s.ReadAll()
	if err != nil || len(all) != 5 {
		t.Errorf("%d episodes, want 5 (%v)", len(all), err)
	}
	for _, id := range made {
		if !slices.ContainsFunc(all, func(e Episode) bool { return e.ID == id }) {
			t.Errorf("lost episode %s", id)
		}
	}
	// Another process can hold the lock file open, so it stays.
	if _, err := os.Stat(s.ShardPath("idle") + ".lock"); err != nil {
		t.Errorf("lock file removed: %v", err)
	}
}

// One unreadable holder makes only its own item unavailable, and is reported.
func TestDamagedHolderAffectsOnlyItsItem(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "a", "a", "root", "good", time.Now())
	mustOpen(t, s, "b", "b", "root", "bad", time.Now())
	if err := os.WriteFile(holderPath(s.dir, "bad"), []byte("<<<<<<< HEAD\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var reported []string
	OnDamage = func(err error) { reported = append(reported, err.Error()) }
	t.Cleanup(func() { OnDamage = nil })
	if rows := activeRows(t, s); len(rows) != 1 || rows[0].WorkItemID != "good" {
		t.Fatalf("current claims %+v", rows)
	}
	if len(reported) == 0 || !strings.Contains(reported[0], "holder-bad.json") {
		t.Errorf("damage not reported: %q", reported)
	}
	if d := s.Damaged(); len(d) != 1 || !errors.Is(d[0], ErrDamagedHolder) {
		t.Errorf("damaged %v", d)
	}
	if _, _, err := s.Open("a", Episode{WorkItemID: "good", SessionID: "a", AgentID: "root"}); err != nil {
		t.Errorf("renew an unrelated claim: %v", err)
	}
	if n, err := s.CloseAllForSession("a", "a", OutcomeReleased, time.Now()); err != nil || n != 1 {
		t.Errorf("close an unrelated claim: %d %v", n, err)
	}
	if _, _, err := s.Open("z", Episode{WorkItemID: "bad", SessionID: "z", AgentID: "root"}); !errors.Is(err, ErrDamagedHolder) {
		t.Errorf("start of the damaged item: %v", err)
	}
	if _, err := s.Reconcile(func(string) bool { return true }, time.Now()); err != nil {
		t.Errorf("reconcile: %v", err)
	}
}

// A damaged holder does not keep a legacy store from migrating.
func TestMigrationSkipsDamagedHolder(t *testing.T) {
	s := testStore(t)
	rows := []Episode{}
	for _, item := range []string{"good", "bad"} {
		rows = append(rows, Episode{ID: item, RootSessionID: "a", SessionID: "a", AgentID: "root", WorkItemID: item, StartedAt: time.Now()})
	}
	if err := writeAllLocked(s.ShardPath("a"), rows); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(holderPath(s.dir, "bad"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	inWorker(t, func() {
		if got := activeRows(t, s); len(got) != 1 || got[0].WorkItemID != "good" {
			t.Errorf("worker revived a damaged holder: %v", got)
		}
	})
	if got := activeRows(t, s); len(got) != 1 || got[0].WorkItemID != "good" {
		t.Fatal(got)
	}
}
