package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/spawnqueue"
)

func approvedSwitch(t *testing.T, dir string, e *CloudEvent) delivery {
	t.Helper()
	got := PrepareSwitch(dir, e)
	if got.ID == "" || got.Action != "switch" {
		t.Fatal(got)
	}
	if result := MaySwitch(dir, e.SessionID, e.SessionID, got.ID); result.Action != "switch" {
		t.Fatal(result)
	}
	return loadDelivery(dir, e.SessionID, got.ID)
}

func TestDeliveryVeto(t *testing.T) {
	for _, why := range []string{"keep", "stale", "resume", "clear", "second", "wrong id", "cancel"} {
		t.Run(why, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			d := PrepareSwitch(dir, e)
			if d.Action != "switch" {
				t.Fatal(d)
			}
			sid := e.SessionID
			switch why {
			case "keep":
				if err := KeepSession(dir, sid); err != nil {
					t.Fatal(err)
				}
			case "stale":
				setClaimItemStatus(t, dir, briefItemID, "in-progress")
			case "resume":
				sid = "resumed"
			case "clear":
				endByClear(t, dir, sid, false)
			case "second":
				e.Prompt = "second"
				PrepareSwitch(dir, e)
			case "wrong id":
				d.ID = "other"
			case "cancel":
				if err := CancelSwitch(dir, sid, d.ID); err != nil {
					t.Fatal(err)
				}
			}
			if got := MaySwitch(dir, sid, e.SessionID, d.ID); got.Action != "leave" || got.Notice == "" {
				t.Fatal(got)
			}
		})
	}
}

func TestDeliveryIsolated(t *testing.T) {
	dir, e := switchEvent(t, "ask")
	first := PrepareSwitch(dir, e)
	e.Prompt = "new request"
	e.TranscriptPath = transcriptAt(t, t.TempDir(), 260000, time.Now().Add(-2*time.Hour))
	if r := switchPrompt(t, e); r.Decision != "block" || !strings.Contains(r.Reason, "already") {
		t.Fatal(r)
	}
	ds := readDeliveries(dir, e.SessionID)
	if len(ds) != 2 || ds[0].ID != first.ID || ds[0].Text != "deliver this once" || ds[1].Text != "new request" || ds[0].ID == ds[1].ID {
		t.Fatal(ds)
	}
	old := switchHarness
	t.Cleanup(func() { switchHarness = old })
	switchHarness = func() (string, bool) { return "restarted", true }
	endByClear(t, dir, e.SessionID, false)
	got := afterClear(dir, "new")
	if !strings.Contains(got, "deliver this once") || strings.Contains(got, "new request") || !strings.Contains(got, "follow-up") {
		t.Fatal(got)
	}
	if current := readDeliveries(dir, e.SessionID); current[0].State != "owned" || current[1].State != "returned" {
		t.Fatal(current)
	}
}

func TestDeliveryClaimRace(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	results := make(chan bool, 2)
	for _, to := range []string{"one", "two"} {
		go func() { results <- claimDelivery(dir, d, to) }()
	}
	if <-results == <-results {
		t.Fatal("expected one winner")
	}
}

func TestDeliveryManualBoundaries(t *testing.T) {
	for _, why := range []string{"stale", "tampered", "unrelated", "failed move"} {
		t.Run(why, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			d := approvedSwitch(t, dir, e)
			if why == "stale" {
				d.Created = time.Now().Add(-time.Hour)
			}
			if why == "tampered" {
				d.Text = "wrong"
			}
			if err := d.save(dir); err != nil {
				t.Fatal(err)
			}
			endByClear(t, dir, e.SessionID, false)
			if why == "unrelated" {
				RecordSessionEndNote(&CloudEvent{SessionID: "unrelated", Reason: "resume"}, dir)
			}
			if why == "failed move" {
				t.Setenv(DelegateRunEnv, "worker")
			}
			got := afterClear(dir, "new")
			if strings.Contains(got, e.Prompt) || strings.Contains(got, "wrong") {
				t.Fatal(got)
			}
			if why != "unrelated" && !strings.Contains(got, "held") && !strings.Contains(got, "expired") {
				t.Fatal(got)
			}
			if why == "failed move" && !strings.Contains(got, "Ownership") {
				t.Fatal(got)
			}
			want := map[string]string{"stale": "returned", "tampered": "returned", "unrelated": "approved", "failed move": "cleared"}[why]
			if ds := readDeliveries(dir, e.SessionID); ds[0].State != want {
				t.Fatal(ds)
			}
		})
	}
}

func TestDeliveryReplay(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, e.SessionID, false)
	afterClear(dir, "fresh")
	if got := DeliveryStatus(dir, "fresh", d.Source, d.ID); got.Prompt != e.Prompt {
		t.Fatal(got)
	}
	var seen audience
	if r := seen.prompt(t, dir, "fresh", "unrelated"); r.Decision != "block" {
		t.Fatal(r)
	}
	if r := seen.prompt(t, dir, "fresh", d.Text); r.Decision == "block" {
		t.Fatal(r)
	}
	if got := DeliveryStatus(dir, "fresh", d.Source, d.ID); got.Action != "done" || got.Prompt != "" || got.Notice == "" {
		t.Fatal(got)
	}
	if r := seen.prompt(t, dir, "fresh", d.Text); r.Decision != "block" || !strings.Contains(r.Reason, "once more") {
		t.Fatal("duplicate ran", r)
	}
	seen.stop(t, dir, "fresh")
	if ds := readDeliveries(dir, d.Source); ds[0].State != "delivered" {
		t.Fatal(ds)
	}
}

// The model answered after the submission, so a replay is refused once even
// when the turn was interrupted before its Stop.
func TestDeliveryReplayAfterModelCall(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, e.SessionID, false)
	var seen audience
	seen.start(t, dir, recoveryID, "clear")
	seen.prompt(t, dir, recoveryID, d.Text)
	seen.transcript = filepath.Join(t.TempDir(), "sess.jsonl")
	record(t, seen.transcript, userLine(seen.turn, d.Text), answerLine("done"))
	if r := seen.prompt(t, dir, recoveryID, d.Text); r.Decision != "block" || !strings.Contains(r.Reason, "already ran") {
		t.Fatal(r)
	}
	if r := seen.prompt(t, dir, recoveryID, d.Text); r.Decision == "block" || loadDelivery(dir, d.Source, d.ID).State != delivered {
		t.Fatal(r)
	}
}

func TestDeliveryBypass(t *testing.T) {
	for _, text := range []string{"/resume", "[Image #1] explain", "[Pasted text #3]"} {
		dir, e := switchEvent(t, "")
		e.Prompt = text
		if got := PrepareSwitch(dir, e); got.Action != "leave" {
			t.Fatal(got)
		}
		if r := switchPrompt(t, e); r.Decision == "block" {
			t.Fatal(r)
		}
	}
	dir, e := switchEvent(t, "oops")
	if r := PrepareSwitch(dir, e); r.Action != "ask" || !strings.Contains(r.Notice, "oops") {
		t.Fatal(r)
	}
}

func TestDeliveryLateOwnership(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, e.SessionID, false)
	got := DeliveryStatus(dir, "fresh", d.Source, d.ID)
	if got.Action != "waiting" || !strings.Contains(got.Notice, "ownership") {
		t.Fatal(got)
	}
	afterClear(dir, "fresh")
	if got := DeliveryStatus(dir, "fresh", d.Source, d.ID); got.Action != "claimed" || got.Prompt != e.Prompt {
		t.Fatal(got)
	}
}

func TestDeliveryVisibleNotice(t *testing.T) {
	for _, failure := range []bool{false, true} {
		dir, e := switchEvent(t, "ask")
		got := PrepareSwitch(dir, e)
		if got.Action != "ask" {
			t.Fatal(got)
		}
		endByClear(t, dir, e.SessionID, false)
		want := "follow-up"
		if failure {
			want = "Ownership transfer failed"
			if err := os.MkdirAll(filepath.Join(dir, ".wipnote", "delegate", spawnqueue.FileName), 0700); err != nil {
				t.Fatal(err)
			}
		}
		r, err := SessionStart(&CloudEvent{Harness: HarnessClaude, Source: "clear", SessionID: "ab1c2d3e-aaaa-bbbb-cccc-111122223333", CWD: dir}, dir)
		if err != nil || !strings.Contains(r.SystemMessage, want) {
			t.Errorf("want %s, got %q (%v)", want, r.SystemMessage, err)
		}
		if failure {
			if strings.Contains(r.AdditionalContext, e.Prompt) {
				t.Error("sent before ownership")
			}
			if ds := readDeliveries(dir, e.SessionID); ds[0].State != "cleared" {
				t.Error(ds)
			}
		}
	}
}

func TestDeliveryReceiptEndsWithTurn(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, e.SessionID, false)
	var seen audience
	seen.start(t, dir, recoveryID, "clear")
	if r := seen.prompt(t, dir, recoveryID, d.Text); r.Decision == "block" {
		t.Fatal(r)
	}
	seen.stop(t, dir, recoveryID)
	if r := seen.prompt(t, dir, recoveryID, d.Text); r.Decision == "block" {
		t.Fatal("legitimate repeat after completed turn")
	}
}

func TestDeliveryThresholdSignal(t *testing.T) {
	dir, e := switchEvent(t, "")
	b, err := json.Marshal(ColdResumeStatus(dir, e.SessionID, e.TranscriptPath, time.Now()))
	if err != nil || !strings.Contains(string(b), `"switch_at":250000`) {
		t.Fatalf("%s %v", b, err)
	}
}

func TestDeliveryInvalidTypes(t *testing.T) {
	for _, raw := range []string{"false", "42", "null"} {
		dir, e := switchEvent(t, "")
		if err := os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(`{"usage":{"fresh_start":`+raw+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if r := PrepareSwitch(dir, e); r.Action != "ask" || !strings.Contains(r.Notice, raw) {
			t.Errorf("%s gave %+v", raw, r)
		}
	}
}

func TestDestinationKeepCancelsClaim(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	if err := KeepSession(dir, "fresh"); err != nil {
		t.Fatal(err)
	}
	if !claimDelivery(dir, d, "fresh") {
		t.Fatal("missing claim")
	}
	if got := loadDelivery(dir, d.Source, d.ID); got.State != returned {
		t.Fatalf("state %s, want returned", got.State)
	}
}
