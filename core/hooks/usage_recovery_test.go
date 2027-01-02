package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/spawnqueue"
)

const recoveryID = "ab1c2d3e-aaaa-bbbb-cccc-111122223333"

func restartDelivery(t *testing.T, dir, sid, source string) *HookResult {
	t.Helper()
	result, err := SessionStart(&CloudEvent{CWD: dir, SessionID: sid, Source: source, Harness: HarnessClaude}, dir)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestRecoveryAbandonedApproval(t *testing.T) {
	dir, e := switchEvent(t, "")
	approvedSwitch(t, dir, e)
	restartDelivery(t, dir, e.SessionID, "resume")
	if d := activeDelivery(dir, e.SessionID); d.State != "held" {
		t.Fatal(d)
	}
	endByClear(t, dir, e.SessionID, false)
	r := restartDelivery(t, dir, recoveryID, "clear")
	if !strings.Contains(r.AdditionalContext, e.Prompt) || !strings.Contains(r.SystemMessage, "follow-up") {
		t.Fatal(r)
	}
}

func TestRecoveryExpiredOwned(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, e.SessionID, false)
	afterClear(dir, recoveryID)
	d = readDeliveries(dir, d.Source)[0]
	d.Created = time.Now().Add(-time.Hour)
	if err := d.save(dir); err != nil {
		t.Fatal(err)
	}
	e.SessionID = recoveryID
	e.TranscriptPath = ""
	e.Prompt = "another"
	r := switchPrompt(t, e)
	if r.Decision == "block" || !strings.Contains(r.SystemMessage, "expired") || !strings.Contains(r.SystemMessage, d.Text) {
		t.Fatal(r)
	}
	if activeDelivery(dir, d.Source).ID != "" {
		t.Fatal("expired record blocked the queue")
	}
	if r := switchPrompt(t, e); r.Decision == "block" {
		t.Fatal(r)
	}
}

func TestRecoveryOwnership(t *testing.T) {
	dir, e := switchEvent(t, "ask")
	PrepareSwitch(dir, e)
	endByClear(t, dir, e.SessionID, false)
	path := filepath.Join(dir, ".wipnote", "delegate", spawnqueue.FileName)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if r := restartDelivery(t, dir, recoveryID, "clear"); !strings.Contains(r.SystemMessage, "failed") {
		t.Fatal(r)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r := restartDelivery(t, dir, recoveryID, "resume")
	if !strings.Contains(r.AdditionalContext, e.Prompt) || activeDelivery(dir, e.SessionID).State != "owned" {
		t.Fatal(r)
	}
}

func TestRecoveryVetoAfterApproval(t *testing.T) {
	for _, why := range []string{"keep", "cancel", "second"} {
		t.Run(why, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			d := approvedSwitch(t, dir, e)
			switch why {
			case "keep":
				if err := KeepSession(dir, e.SessionID); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				if err := CancelSwitch(dir, e.SessionID, d.ID); err != nil {
					t.Fatal(err)
				}
			case "second":
				e.Prompt = "queued text"
				PrepareSwitch(dir, e)
			}
			endByClear(t, dir, e.SessionID, false)
			r := restartDelivery(t, dir, recoveryID, "clear")
			if !strings.Contains(r.SystemMessage, d.Text) || !strings.Contains(r.SystemMessage, "cancel") || strings.Contains(r.AdditionalContext, d.Text) {
				t.Fatal(r)
			}
			if why == "second" && !strings.Contains(r.SystemMessage, e.Prompt) {
				t.Fatal(r)
			}
			if activeDelivery(dir, e.SessionID).ID != "" {
				t.Fatal("stranded prompt")
			}
		})
	}
}

func TestRecoveryUnchangedSource(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	if got := DeliveryStatus(dir, e.SessionID, e.SessionID, d.ID); got.Action != "waiting" || got.Notice == "" {
		t.Fatal(got)
	}
}

func TestRecoveryManualVeto(t *testing.T) {
	dir, e := switchEvent(t, "")
	if err := KeepSession(dir, e.SessionID); err != nil {
		t.Fatal(err)
	}
	if got := ManualFreshStart(dir, e.SessionID, e.TranscriptPath, time.Now(), false); got.Handoff != "" || got.NotReady == "" {
		t.Fatal(got)
	}
	if got := ManualFreshStart(dir, e.SessionID, e.TranscriptPath, time.Now(), true); got.Handoff == "" {
		t.Fatal(got)
	}
}

func TestRecoveryQueue(t *testing.T) {
	dir, e := switchEvent(t, "ask")
	PrepareSwitch(dir, e)
	e.Prompt = "queued text"
	PrepareSwitch(dir, e)
	endByClear(t, dir, e.SessionID, false)
	r := restartDelivery(t, dir, recoveryID, "clear")
	if !strings.Contains(r.AdditionalContext, "deliver this once") || strings.Contains(r.AdditionalContext, e.Prompt) || !strings.Contains(r.SystemMessage, e.Prompt) {
		t.Fatal(r)
	}
	if got := readDeliveries(dir, e.SessionID); len(got) != 2 || got[1].State != "returned" {
		t.Fatal(got)
	}
}

func TestRecoveryVersion(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	if d.Version != 2 {
		t.Fatal(d)
	}
	endByClear(t, dir, e.SessionID, false)
	afterClear(dir, recoveryID)
	if next := readDeliveries(dir, e.SessionID)[0]; next.State != "owned" || next.Version != 4 {
		t.Fatal(next)
	}
	if _, err := advance(dir, d, deliveryFacts{Cancel: true}); err == nil {
		t.Fatal("stale approval overwrote a later version")
	}
}

func TestRecoveryAttachmentAndSlash(t *testing.T) {
	dir, e := switchEvent(t, "")
	approvedSwitch(t, dir, e)
	endByClear(t, dir, e.SessionID, false)
	afterClear(dir, recoveryID)
	e.SessionID = recoveryID
	e.TranscriptPath = ""
	for _, text := range []string{"/resume", "[Image #1] hi"} {
		e.Prompt = text
		if r := switchPrompt(t, e); r.Decision == "block" {
			t.Fatal(r)
		}
	}
}

func TestRecoveryStopExpiry(t *testing.T) {
	dir, e := switchEvent(t, "ask")
	PrepareSwitch(dir, e)
	d := activeDelivery(dir, e.SessionID)
	d.Created = time.Now().Add(-time.Hour)
	if err := d.save(dir); err != nil {
		t.Fatal(err)
	}
	r := usageHandoffOnStop(e, dir, e.SessionID)
	if !strings.Contains(r.SystemMessage, d.Text) || activeDelivery(dir, e.SessionID).ID != "" {
		t.Fatal(r)
	}
}

func TestRecoveryCancelWithQueue(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	e.Prompt = "held second"
	PrepareSwitch(dir, e)
	if err := CancelSwitch(dir, d.Source, d.ID); err != nil {
		t.Fatal(err)
	}
	endByClear(t, dir, d.Source, false)
	r := restartDelivery(t, dir, recoveryID, "clear")
	if !strings.Contains(r.SystemMessage, d.Text) || !strings.Contains(r.SystemMessage, e.Prompt) || strings.Contains(r.AdditionalContext, e.Prompt) {
		t.Fatal(r)
	}
}

func TestRecoveryPollAfterKeep(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, d.Source, false)
	afterClear(dir, recoveryID)
	if err := KeepSession(dir, d.Source); err != nil {
		t.Fatal(err)
	}
	got := DeliveryStatus(dir, recoveryID, d.Source, d.ID)
	if got.Action != "returned" || got.Prompt != d.Text {
		t.Fatal(got)
	}
}

func TestRecoveryAfterMoveReceipt(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, d.Source, false)
	if !claimDelivery(dir, d, recoveryID) {
		t.Fatal("claim")
	}
	newest, _ := readHandoffLog(dir)
	consumeHandoff(dir, recoveryID, newest[d.Source], false, time.Now())
	if _, to := sessionSwitchFor(dir, d.Source); to != recoveryID {
		t.Fatal(to)
	}
	r := restartDelivery(t, dir, recoveryID, "resume")
	if !strings.Contains(r.AdditionalContext, d.Text) || activeDelivery(dir, d.Source).State != "owned" {
		t.Fatal(r)
	}
}

func TestRecoveryApprovalTimeout(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	d.Changed = time.Now().Add(-31 * time.Second)
	if err := d.save(dir); err != nil {
		t.Fatal(err)
	}
	if got := DeliveryStatus(dir, d.Source, d.Source, d.ID); got.Action != "manual" || activeDelivery(dir, d.Source).State != "held" {
		t.Fatal(got)
	}
}

func TestRecoveryTerminalThenNewRequest(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	if err := CancelSwitch(dir, d.Source, d.ID); err != nil {
		t.Fatal(err)
	}
	e.Prompt = "new automatic request"
	next := approvedSwitch(t, dir, e)
	endByClear(t, dir, d.Source, false)
	afterClear(dir, recoveryID)
	if got := DeliveryStatus(dir, recoveryID, d.Source, next.ID); got.Action != "claimed" || got.Prompt != e.Prompt {
		t.Fatal(got)
	}
}

func TestRecoveryReturnOnResume(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	if err := CancelSwitch(dir, d.Source, d.ID); err != nil {
		t.Fatal(err)
	}
	r := restartDelivery(t, dir, d.Source, "resume")
	if !strings.Contains(r.SystemMessage, d.Text) || strings.Contains(r.AdditionalContext, d.Text) {
		t.Fatal(r)
	}
}

func TestRecoveryManualRetryOnSubmission(t *testing.T) {
	dir, e := switchEvent(t, "ask")
	PrepareSwitch(dir, e)
	d := activeDelivery(dir, e.SessionID)
	endByClear(t, dir, d.Source, false)
	if !claimDelivery(dir, d, recoveryID) {
		t.Fatal("claim")
	}
	e.SessionID = recoveryID
	e.TranscriptPath = ""
	e.Prompt = "continue"
	r := switchPrompt(t, e)
	if r.Decision == "block" || !strings.Contains(r.AdditionalContext, d.Text) {
		t.Fatal(r)
	}
}

func TestRecoveryCancelAfterPoll(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, d.Source, false)
	afterClear(dir, recoveryID)
	if got := DeliveryStatus(dir, recoveryID, d.Source, d.ID); got.Action != "claimed" {
		t.Fatal(got)
	}
	if err := CancelSwitch(dir, d.Source, d.ID); err != nil {
		t.Fatal(err)
	}
	e.SessionID = recoveryID
	e.TranscriptPath = ""
	if r := switchPrompt(t, e); r.Decision != "block" || !strings.Contains(r.Reason, "cancel") {
		t.Fatal(r)
	}
	e.Prompt = "unrelated"
	if r := switchPrompt(t, e); r.Decision == "block" {
		t.Fatal(r)
	}
}
