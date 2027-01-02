package hooks

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/sessionmove"
)

func interruptedMove(t *testing.T, step string) string {
	t.Helper()
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "old", briefItemID, time.Hour)
	writeUsageHandoff(dir, "old", 100)
	newest, _ := readHandoffLog(dir)
	stop := errors.New("interrupted")
	tx := ownershipSwitch{dir: dir, rec: newest["old"], to: "fresh", named: true, now: time.Now()}
	tx.after = func(at string) error {
		if at == step {
			return stop
		}
		return nil
	}
	if _, _, err := tx.run(); !errors.Is(err, stop) {
		t.Fatalf("stop %s: %v", step, err)
	}
	return dir
}

func recoverMove(t *testing.T, dir string) {
	t.Helper()
	if _, err := SessionStart(&CloudEvent{SessionID: "fresh", Source: "resume"}, dir); err != nil {
		t.Fatal(err)
	}
	wantHeld(t, dir, "fresh", briefItemID)
	if openIn(t, dir, "old") != 0 || openIn(t, dir, "fresh") != 1 {
		t.Fatal("wrong claim count")
	}
}

func TestReviewNamedSourceExit(t *testing.T) {
	dir := interruptedMove(t, "intent")
	endByClear(t, dir, "old", false)
	recoverMove(t, dir)
}

func TestReviewExitWhileSwitching(t *testing.T) {
	dir := interruptedMove(t, "intent")
	newest, _ := readHandoffLog(dir)
	tx := ownershipSwitch{dir: dir, rec: newest["old"], to: "fresh", named: true, now: time.Now()}
	tx.after = func(at string) error {
		if at == "state" {
			endByClear(t, dir, "old", false)
		}
		return nil
	}
	if _, _, err := tx.run(); err != nil {
		t.Fatal(err)
	}
	wantHeld(t, dir, "fresh", briefItemID)
}

func TestReviewInterruptedReleaseHasOneOwner(t *testing.T) {
	for _, step := range []string{"open", "release"} {
		t.Run(step, func(t *testing.T) { checkInterruptedOwner(t, step) })
	}
}

func checkInterruptedOwner(t *testing.T, step string) {
	dir := interruptedMove(t, step)
	if openIn(t, dir, "old")+openIn(t, dir, "fresh") != 1 {
		t.Fatal("expected one visible owner")
	}
	store := claimledger.NewStore(usageStoreDir(dir))
	rows, err := store.CurrentClaims()
	if err != nil || claimledger.OpenOwners(rows)[briefItemID] == "" {
		t.Errorf("unowned after interrupted write %v", err)
	}
	_, opened, err := store.Open("third", claimledger.Episode{SessionID: "third", AgentID: "__root__", WorkItemID: briefItemID}, claimledger.Sharing{Restore: true})
	if err != claimledger.ErrHeld || opened {
		t.Fatalf("competing restore %v %v", opened, err)
	}
	recoverMove(t, dir)
}

func TestReviewNewOfferCannotSteal(t *testing.T) {
	for _, step := range []string{"intent", "release", "open"} {
		t.Run(step, func(t *testing.T) {
			dir := interruptedMove(t, step)
			writeUsageHandoff(dir, "old", 200)
			startupFrom(t, dir, "other", "old")
			recoverMove(t, dir)
			if openIn(t, dir, "other") != 0 {
				t.Fatal("second pickup took ownership")
			}
			if err := OfferHandoff(dir, "old", time.Now()); err != nil {
				t.Fatal(err)
			}
			startupFrom(t, dir, "third", "old")
			if _, to := sessionSwitchFor(dir, "old"); to != "fresh" {
				t.Fatalf("route changed to %q", to)
			}
		})
	}
}

func TestReviewChain(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "a", briefItemID, time.Minute)
	for _, m := range []sessionmove.Move{{From: "a", To: "b"}, {From: "b", To: "c"}} {
		writeUsageHandoff(dir, m.From, 100)
		startupFrom(t, dir, m.To, m.From)
	}
	wantHeld(t, dir, "c", briefItemID)
	if _, to := sessionSwitchFor(dir, "a"); to != "c" {
		t.Fatalf("redirected to %s", to)
	}
}

func TestReviewManyOpenItems(t *testing.T) {
	st := &resumeState{}
	for i := range 240 {
		st.History = append(st.History, resumeItem{ID: fmt.Sprintf("item-%08d", i), Steps: []resumeStep{{Text: fmt.Sprintf("Check %03d", i)}}})
		st.Workers = append(st.Workers, resumeWorker{strings.Repeat("w", 80), "item", "running"})
	}
	out := handoffBody("old", "", renderResumeBrief(st), 0, nil)
	for i := range 240 {
		if !strings.Contains(out, fmt.Sprintf("item-%08d — Check %03d", i, i)) {
			t.Fatalf("missing item or action %d", i)
		}
	}
	if !strings.Contains(out, "wipnote context-pack") {
		t.Fatal("missing details")
	}
}

func TestReviewExitBeforeEndNoteVisible(t *testing.T) {
	dir := interruptedMove(t, "intent")
	closeClaimEpisodesCheap(dir, "old", claimledger.OutcomeAbandoned, time.Now().UTC())
	recoverMove(t, dir)
}
