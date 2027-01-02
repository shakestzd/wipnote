package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
)

func cloudRow() delegationledger.Record {
	return delegationledger.Record{ID: delegationledger.NewRunID(), Mode: delegationledger.ModeCloud, Harness: "codex", Name: "remote", CallerSession: "sess-caller", WorkItem: itemFor("w1")}
}

func TestCloudWatchReceipt(t *testing.T) {
	e := newEnv(t)
	r := cloudRow()
	if _, err := e.deps.Ledger.Open(r); err != nil {
		t.Fatal(err)
	}
	e.deps.CloudLook = func(context.Context, delegationledger.Record, bool) (WaitResult, bool) {
		return WaitResult{Run: r.ID, Name: r.Name, Outcome: OutcomeUnknown}, true
	}
	if got := watchLines(t, e, r.CallerSession); !strings.Contains(got, "state=unknown") {
		t.Errorf("open: %s", got)
	}
	e.closeRun(r.ID)
	if got := watchLines(t, e, r.CallerSession); !strings.Contains(got, "state=stopped") {
		t.Errorf("closed: %s", got)
	}
	if got := watchLines(t, e, r.CallerSession); got != WatchNone {
		t.Errorf("duplicate: %s", got)
	}
}

func TestCloudSharesCallerAndReleasesOnlyWorker(t *testing.T) {
	e := newEnv(t)
	e.deps.Claims = withClaims(e)
	r := cloudRow()
	claim(t, e.deps.Claims, r.CallerSession, r.WorkItem)
	if err := ReserveCloud(e.deps, r, func([]delegationledger.Record, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	open, ok := e.deps.Ledger.ReadOpen()
	if !ok || !open.WorkersOf(r.CallerSession)[r.ID] || !open.Family("", r.ID)[r.CallerSession] || len(open.InteractiveForItem(r.WorkItem)) != 1 {
		t.Error("missing live cloud worker")
	}
	if !episodeOf(t, e.deps.Claims, r.ID, r.WorkItem).IsOpen() {
		t.Fatal("no worker claim")
	}
	if _, err := checkLive(context.Background(), e.deps, SpawnOptions{Name: "local", WorkItem: r.WorkItem}); !errors.Is(err, ErrLiveWorker) {
		t.Errorf("local spawn: %v", err)
	}
	if err := StopCloud(e.deps, r); err != nil {
		t.Fatal(err)
	}
	if episodeOf(t, e.deps.Claims, r.ID, r.WorkItem).Outcome != claimledger.OutcomeAbandoned || !episodeOf(t, e.deps.Claims, r.CallerSession, r.WorkItem).IsOpen() {
		t.Error("wrong claims after stop")
	}
}

func TestCloudRefusesUnrelatedHolder(t *testing.T) {
	e := newEnv(t)
	e.deps.Claims = withClaims(e)
	r := cloudRow()
	claim(t, e.deps.Claims, "unrelated", r.WorkItem)
	if err := ReserveCloud(e.deps, r, func([]delegationledger.Record, string) error { return nil }); !errors.Is(err, claimledger.ErrHeld) {
		t.Errorf("reserve: %v", err)
	}
	if open, ok := e.deps.Ledger.ReadOpen(); !ok || open.CloudName(r.Name) {
		t.Error("left cloud reservation")
	}
}

func TestCloudWatchNextTurn(t *testing.T) {
	e := newEnv(t)
	r := cloudRow()
	if _, err := e.deps.Ledger.Open(r); err != nil {
		t.Fatal(err)
	}
	turn := 1
	e.deps.CloudLook = func(context.Context, delegationledger.Record, bool) (WaitResult, bool) {
		return WaitResult{Run: r.ID, Name: r.Name, Outcome: OutcomeDone, Turn: turn}, true
	}
	for ; turn <= 2; turn++ {
		if got := watchLines(t, e, r.CallerSession); !strings.Contains(got, "state=done") {
			t.Errorf("turn %d: %s", turn, got)
		}
	}
}

func TestCloudSiblingClaims(t *testing.T) {
	e := newEnv(t)
	e.deps.Claims = withClaims(e)
	first, second := cloudRow(), cloudRow()
	second.Name = "sibling"
	allow := func([]delegationledger.Record, string) error { return nil }
	for _, row := range []delegationledger.Record{first, second} {
		if err := ReserveCloud(e.deps, row, allow); err != nil {
			t.Fatal(err)
		}
	}
	stranger := cloudRow()
	stranger.CallerSession = "unrelated"
	stranger.Name = "other"
	if err := ReserveCloud(e.deps, stranger, allow); !errors.Is(err, claimledger.ErrHeld) {
		t.Errorf("foreign caller: %v", err)
	}
	if err := StopCloud(e.deps, first); err != nil {
		t.Fatal(err)
	}
	if !episodeOf(t, e.deps.Claims, second.ID, second.WorkItem).IsOpen() {
		t.Fatal("sibling lost its claim")
	}
}
