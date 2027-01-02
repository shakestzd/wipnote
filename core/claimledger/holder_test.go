package claimledger

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/sessionledger"
)

func checkHolder(t *testing.T, s *Store, root string, version int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.Dir(), "holder-item.json"))
	var got struct {
		Root    string
		Version int
		Sharers map[string]string
	}
	if err != nil || json.Unmarshal(b, &got) != nil || got.Root != root || got.Version != version {
		t.Fatalf("holder %s %v", b, err)
	}
	if version == 2 && got.Sharers["second"] != "forced" {
		t.Fatal(got.Sharers)
	}
}

func TestHolderMigratesReleaseShardsOnce(t *testing.T) {
	s := testStore(t)
	path := s.ShardPath("first")
	old := Episode{ID: "original", RootSessionID: "first", SessionID: "first", AgentID: "root", WorkItemID: "item", StartedAt: time.Now().UTC()}
	if err := writeAllLocked(path, []Episode{old}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.CurrentClaims()
	if err != nil || len(rows) != 1 || rows[0].ID != "original" {
		t.Fatal(rows, err)
	}
	checkHolder(t, s, "first", 1)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rows, err = s.CurrentClaims()
	if err != nil || len(rows) != 1 || rows[0].SessionID != "first" {
		t.Fatal(rows, err)
	}
	mustOpen(t, s, "second", "second", "root", "item", time.Now())
	checkHolder(t, s, "first", 2)
	if history, err := readRows(path); err != nil || len(history) != 1 || history[0].ID != "original" {
		t.Fatal(history, err)
	}
}

func TestHolderRejectsWrongRoot(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "first", "first", "root", "item", time.Now())
	if _, _, err := s.Open("first", Episode{RootSessionID: "second", SessionID: "second", AgentID: "root", WorkItemID: "item"}); err == nil {
		t.Fatal("mismatched root accepted")
	}
}

func TestHolderRequiresNamedTakeover(t *testing.T) {
	s := testStore(t)
	now := time.Now().UTC()
	sessions := sessionledger.NewStore(s.wipnoteDir)
	if _, err := sessions.Open(sessionledger.Record{SessionID: "aaaabbbb-cccc-dddd-eeee-ffff00004444", Harness: "claude", ProjectDir: ".", StartedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, s, "aaaabbbb-cccc-dddd-eeee-ffff00004444", "aaaabbbb-cccc-dddd-eeee-ffff00004444", "root", "item", now.Add(-time.Minute))
	if err := sessions.Close("aaaabbbb-cccc-dddd-eeee-ffff00004444", now); err != nil {
		t.Fatal(err)
	}
	e := Episode{SessionID: "second", AgentID: "root", WorkItemID: "item"}
	if _, _, err := s.Open("second", e); err != ErrHeld {
		t.Fatalf("automatic takeover %v", err)
	}
	if _, _, err := s.Open("second", e, Sharing{TakeoverDead: true}); err != nil {
		t.Fatal(err)
	}
	h, err := s.loadHolder("item")
	if err != nil || h.Reason != "dead-session takeover" || len(h.Active) != 1 || h.Root != "second" {
		t.Fatal(h, err)
	}
	if _, err := s.CloseAllForSession("second", "second", OutcomeAbandoned, time.Now()); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, s, "third", "third", "root", "item", time.Now())
	if h, err := s.loadHolder("item"); err != nil || h.Reason != "" {
		t.Fatalf("stale takeover reason: %+v, %v", h, err)
	}
}

func TestHolderEmptySurvivesStaleShard(t *testing.T) {
	s := testStore(t)
	e := mustOpen(t, s, "first", "first", "root", "item", time.Now())
	if _, err := s.CloseAllForSession("first", "", OutcomeAbandoned, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := writeAllLocked(s.ShardPath("first"), []Episode{e}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ReadAll()
	if err != nil || len(rows) != 1 || rows[0].IsOpen() {
		t.Fatal(rows, err)
	}
}

func TestHolderRejectsChangedVersion(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "first", "first", "root", "item", time.Now())
	err := s.WithItems([]string{"item"}, func(open OpenFunc) error {
		path := filepath.Join(s.Dir(), "holder-item.json")
		b, _ := os.ReadFile(path)
		var fields map[string]any
		if json.Unmarshal(b, &fields) != nil {
			t.Fatal("missing versioned holder")
		}
		fields["Version"] = float64(17)
		b, _ = json.Marshal(fields)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		_, _, err := open("fresh", Episode{SessionID: "fresh", AgentID: "root", WorkItemID: "item"}, Sharing{Forced: true})
		return err
	})
	if err == nil {
		t.Fatal("overwrote newer version")
	}
}

func TestHolderReconcileMissingHistory(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "first", "first", "root", "item", time.Now())
	if err := os.Remove(s.ShardPath("first")); err != nil {
		t.Fatal(err)
	}
	got, err := s.Reconcile(func(string) bool { return false }, time.Now())
	if err != nil || got.Episodes != 1 {
		t.Fatal(got, err)
	}
}

func TestHolderSessionEndDoesNotCloseReplacement(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "first", "first", "root", "item", time.Now())
	got, err := s.Reconcile(func(root string) bool {
		if _, err := s.Close(root, root, "root", "item", OutcomeReleased, time.Now()); err != nil {
			t.Fatal(err)
		}
		mustOpen(t, s, root, root, "root", "item", time.Now())
		return false
	}, time.Now())
	if err != nil || got.Episodes != 0 {
		t.Fatal(got, err)
	}
}

func TestHolderTransferRequiresExactSource(t *testing.T) {
	s := testStore(t)
	e := Episode{WorkItemID: "item", SessionID: "fresh", AgentID: "root"}
	if _, _, err := s.Open("fresh", e, Sharing{Transfer: "missing"}); err != ErrHeld {
		t.Fatal("stale transfer", err)
	}
}

func TestHolderPromotesExistingSharer(t *testing.T) {
	s := testStore(t)
	a := mustOpen(t, s, "first", "first", "root", "item", time.Now().Add(-time.Hour))
	b := mustOpen(t, s, "second", "second", "root", "item", time.Now().Add(-time.Minute))
	next := Episode{SessionID: "second", AgentID: "root", WorkItemID: "item", SwitchID: "move"}
	if _, _, err := s.Open("second", next, Sharing{Transfer: a.ID}); err != nil {
		t.Fatal(err)
	}
	h, err := s.loadHolder("item")
	if err != nil || h.Root != "second" || h.SwitchID != "move" || len(h.Active) != 1 || h.Active[0].ID != b.ID || len(h.Sharers) != 0 {
		t.Fatalf("wrong holder %+v %v", h, err)
	}
}

func TestHolderCatchUpRepairsAbandonedAudit(t *testing.T) {
	s := testStore(t)
	now := time.Now().UTC()
	old := mustOpen(t, s, "first", "first", "root", "item", now.Add(-time.Minute))
	if _, err := s.CloseAllForSession("first", "first", OutcomeAbandoned, now); err != nil {
		t.Fatal(err)
	}
	if err := writeAllLocked(s.ShardPath("first"), []Episode{old}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseAllForSession("first", "first", OutcomeAbandoned, now); err != nil {
		t.Fatal(err)
	}
	rows, err := readRows(s.ShardPath("first"))
	if err != nil || len(rows) != 1 || rows[0].IsOpen() {
		t.Fatal(rows, err)
	}
}
