package hooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// thresholdEvents reads dir's events as the report does.
func thresholdEvents(t *testing.T, dir string) []usage.ThresholdEvent {
	t.Helper()
	log, bad := usage.ReadThresholds(usageStoreDir(dir))
	hand, bad2 := usage.ReadHandoffs(usageStoreDir(dir))
	if len(bad)+len(bad2) != 0 {
		t.Fatal(bad, bad2)
	}
	return usage.ThresholdEvents(log, hand)
}

func wantEvent(t *testing.T, dir string, want usage.Outcome, reason string) usage.ThresholdEvent {
	t.Helper()
	evs := thresholdEvents(t, dir)
	if len(evs) != 1 || evs[0].Outcome != want || evs[0].Reason == "" && want != usage.OutcomeReached || reason != "" && evs[0].Reason != reason {
		t.Fatalf("want one event that is %s (%s), got %+v", want, reason, evs)
	}
	return evs[0]
}

func TestThresholdOutcome_RetriesAndTakenCountOnce(t *testing.T) {
	dir, e := switchEvent(t, "")
	thresholdStop(t, e)
	if ev := wantEvent(t, dir, usage.OutcomeReady, ""); ev.Event != usage.EventID(e.SessionID, 250_000, 1) || !ev.Root || ev.Context != 250_000 {
		t.Fatalf("%+v", ev)
	}
	for range 3 {
		if r := switchPrompt(t, e); r.Decision != "block" {
			t.Fatal(r)
		}
	}
	wantEvent(t, dir, usage.OutcomeHeld, "")
	for _, d := range readDeliveries(dir, e.SessionID) {
		if d.Event != usage.EventID(e.SessionID, 250_000, 1) {
			t.Errorf("delivery without the event: %+v", d)
		}
	}
	endByClear(t, dir, e.SessionID, false)
	afterClear(dir, "new")
	if ev := wantEvent(t, dir, usage.OutcomeTaken, "session new took the handoff"); !ev.Ready || !ev.Taken {
		t.Fatalf("%+v", ev)
	}
}

func TestThresholdOutcome_NotReady(t *testing.T) {
	dir, e := switchEvent(t, "")
	setClaimItemStatus(t, dir, briefItemID, "in-progress") // newer than its last note
	for range 2 {
		thresholdStop(t, e)
	}
	if ev := wantEvent(t, dir, usage.OutcomeNotReady, ""); ev.Ready {
		t.Fatalf("%+v", ev)
	}
	if log, _ := usage.ReadThresholds(usageStoreDir(dir)); len(log) != 2 {
		t.Errorf("the same outcome was recorded again: %+v", log)
	}
}

func TestThresholdOutcome_Failed(t *testing.T) {
	dir, e := switchEvent(t, "")
	path, err := sessionFilePath(dir, e.SessionID, usageHandoffFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "blocked"), 0o755); err != nil { // a folder where the file belongs
		t.Fatal(err)
	}
	thresholdStop(t, e)
	wantEvent(t, dir, usage.OutcomeFailed, "")
}

func TestThresholdOutcome_Returned(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := PrepareSwitch(dir, e)
	if err := CancelSwitch(dir, e.SessionID, d.ID); err != nil {
		t.Fatal(err)
	}
	wantEvent(t, dir, usage.OutcomeReturned, cancelledNotice)
}

func TestThresholdOutcome_Kept(t *testing.T) {
	dir, e := switchEvent(t, "")
	PrepareSwitch(dir, e)
	if err := KeepSession(dir, e.SessionID); err != nil {
		t.Fatal(err)
	}
	switchPrompt(t, e) // gives the held prompt back
	wantEvent(t, dir, usage.OutcomeKept, keptReason)
}

func TestThresholdOutcome_SecondCrossingIsASecondEvent(t *testing.T) {
	dir, e := switchEvent(t, "")
	full := e.TranscriptPath
	thresholdStop(t, e)
	e.TranscriptPath = transcriptAt(t, t.TempDir(), 40_000, time.Now())
	thresholdStop(t, e)
	e.TranscriptPath = full
	switchPrompt(t, e)
	evs := thresholdEvents(t, dir)
	if len(evs) != 2 || evs[1].Event != usage.EventID(e.SessionID, 250_000, 2) || evs[0].Outcome != usage.OutcomeReady || evs[1].Outcome != usage.OutcomeHeld {
		t.Fatalf("%+v", evs)
	}
}

func TestThresholdOutcome_DelegateIsNotRoot(t *testing.T) {
	dir, e := switchEvent(t, "")
	t.Setenv(DelegateRunEnv, "run-1")
	thresholdStop(t, e)
	if evs := thresholdEvents(t, dir); len(evs) != 1 || evs[0].Root {
		t.Fatalf("%+v", evs)
	}
}
