package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shakestzd/wipnote/core/spawnqueue"
)

// person and model are everything each has been given so far, read from the
// bytes a hook wrote. A response that was never written reaches neither.
// turn is the id of the last submission that our hook let through. Claude Code
// gives it to Stop. A refused one starts no turn.
type audience struct{ person, model, transcript, turn string }

func (a *audience) write(t *testing.T, event string, r *HookResult) {
	t.Helper()
	var out bytes.Buffer
	if err := emitClaudeResponseForEvent(&out, event, r); err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Decision, Reason, SystemMessage string
		HookSpecificOutput              struct{ AdditionalContext string }
	}
	if err := json.Unmarshal(out.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	a.person += "\n" + wire.Reason + "\n" + wire.SystemMessage
	if wire.Decision != "block" {
		a.model += "\n" + wire.HookSpecificOutput.AdditionalContext
	}
}

func (a *audience) has(text string) bool {
	return strings.Contains(a.person, text) || strings.Contains(a.model, text)
}

func claudeEvent(dir, sid string) *CloudEvent {
	return &CloudEvent{CWD: dir, SessionID: sid, Harness: HarnessClaude}
}

func (a *audience) start(t *testing.T, dir, sid, source string) *HookResult {
	t.Helper()
	r := restartDelivery(t, dir, sid, source)
	a.write(t, "SessionStart", r)
	return r
}

func (a *audience) prompt(t *testing.T, dir, sid, text string) *HookResult {
	t.Helper()
	e := claudeEvent(dir, sid)
	e.Prompt, e.TranscriptPath, e.PromptID = text, a.transcript, uuid.NewString()
	r := switchPrompt(t, e)
	a.write(t, "UserPromptSubmit", r)
	if r.Decision != "block" {
		a.model, a.turn = a.model+"\n"+text, e.PromptID
	}
	return r
}

func (a *audience) stop(t *testing.T, dir, sid string) *HookResult {
	t.Helper()
	e := claudeEvent(dir, sid)
	e.PromptID, e.TranscriptPath = a.turn, a.transcript
	r := thresholdStop(t, e)
	a.write(t, "Stop", r)
	return r
}

func age(t *testing.T, dir string, d delivery, by time.Duration) {
	t.Helper()
	d = loadDelivery(dir, d.Source, d.ID)
	d.Created, d.Changed = d.Created.Add(-by), d.Changed.Add(-by)
	if err := d.save(dir); err != nil {
		t.Fatal(err)
	}
}

func blockMoves(t *testing.T, dir string) (release func()) {
	t.Helper()
	path := filepath.Join(dir, ".wipnote", "delegate", spawnqueue.FileName)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func heldManual(t *testing.T) (string, delivery) {
	t.Helper()
	dir, e := switchEvent(t, "ask")
	if got := PrepareSwitch(dir, e); got.Action != "ask" {
		t.Fatal(got)
	}
	return dir, activeDelivery(dir, e.SessionID)
}

func TestEffectManualTextSurvivesEveryRoute(t *testing.T) {
	for _, route := range []string{"start output lost", "stop finishes the move", "poll finishes the move"} {
		t.Run(route, func(t *testing.T) {
			dir, d := heldManual(t)
			endByClear(t, dir, d.Source, false)
			var seen audience
			if route == "start output lost" {
				restartDelivery(t, dir, recoveryID, "clear")
			} else {
				release := blockMoves(t, dir)
				seen.start(t, dir, recoveryID, "clear")
				release()
			}
			switch route {
			case "stop finishes the move":
				seen.stop(t, dir, recoveryID)
			case "poll finishes the move":
				if got := DeliveryStatus(dir, recoveryID, d.Source, d.ID); got.Notice == "" {
					t.Error("the poll finished the move and told nobody")
				}
			}
			if r := seen.prompt(t, dir, recoveryID, "continue"); r.Decision == "block" {
				t.Fatal(r)
			}
			if !strings.Contains(seen.model, d.Text) {
				t.Fatalf("the model never got the prompt: %+v", loadDelivery(dir, d.Source, d.ID))
			}
			seen.stop(t, dir, recoveryID)
			if got := loadDelivery(dir, d.Source, d.ID); got.State != delivered || got.Text != "" {
				t.Fatal(got)
			}
		})
	}
}

func TestEffectSourceReleasesItsBoundRecord(t *testing.T) {
	for _, state := range []string{cleared, owned} {
		t.Run(state, func(t *testing.T) {
			dir, d := heldManual(t)
			endByClear(t, dir, d.Source, false)
			if state == cleared {
				blockMoves(t, dir)
			}
			var seen audience
			restartDelivery(t, dir, recoveryID, "clear")
			if got := loadDelivery(dir, d.Source, d.ID); got.State != state {
				t.Fatal(got)
			}
			seen.transcript = d.Transcript
			r := seen.prompt(t, dir, d.Source, "still here")
			if r.Decision != "block" || !strings.Contains(r.Reason, "wipnote usage keep") || !strings.Contains(r.Reason, d.Text) {
				t.Fatalf("the refusal must name the prompt and the way out: %q", r.Reason)
			}
			if state == cleared && strings.Contains(r.Reason, "Work moved") {
				t.Fatalf("the move never happened: %q", r.Reason)
			}
			age(t, dir, d, 72*time.Hour)
			seen = audience{}
			if r := seen.prompt(t, dir, d.Source, "still here"); r.Decision == "block" || activeDelivery(dir, d.Source).ID != "" {
				t.Fatal(r)
			}
			if !strings.Contains(seen.person, d.Text) {
				t.Fatalf("the expired prompt reached nobody: %q", seen.person)
			}
		})
	}
}

func TestEffectKeepReleasesFromEitherSession(t *testing.T) {
	for _, from := range []string{"source", "fresh"} {
		t.Run(from, func(t *testing.T) {
			dir, d := heldManual(t)
			endByClear(t, dir, d.Source, false)
			restartDelivery(t, dir, recoveryID, "clear")
			sid := map[string]string{"source": d.Source, "fresh": recoveryID}[from]
			if err := KeepSession(dir, sid); err != nil {
				t.Fatal(err)
			}
			var seen audience
			if r := seen.prompt(t, dir, sid, "go on"); r.Decision == "block" || !strings.Contains(seen.person, d.Text) {
				t.Fatal(r)
			}
		})
	}
}

func TestEffectLostStart(t *testing.T) {
	for _, state := range []string{held, approved} {
		for _, hook := range []string{"prompt", "stop"} {
			t.Run(state+" "+hook, func(t *testing.T) {
				dir, e := switchEvent(t, "")
				d := approvedSwitch(t, dir, e)
				if state == held {
					if err := WithdrawSwitch(dir, d.Source, d.ID); err != nil {
						t.Fatal(err)
					}
				}
				endByClear(t, dir, d.Source, false)
				var seen audience
				if hook == "stop" {
					seen.stop(t, dir, recoveryID)
				}
				r := seen.prompt(t, dir, recoveryID, "continue")
				if state == approved && hook == "stop" && r.Decision == "block" {
					// An automatic record waits for its own text and says so.
					if !strings.Contains(r.Reason, d.Text) {
						t.Fatal(r.Reason)
					}
					r = seen.prompt(t, dir, recoveryID, d.Text)
				}
				if !seen.has(d.Text) || !strings.Contains(seen.model+seen.person, "Work moved from") {
					t.Fatalf("stranded: %+v %+v", r, loadDelivery(dir, d.Source, d.ID))
				}
			})
		}
	}
}

func TestEffectSecondClearFollowsTheChain(t *testing.T) {
	for _, state := range []string{"start lost", cleared, owned} {
		t.Run(state, func(t *testing.T) {
			dir, e := switchEvent(t, "ask")
			holdRoot(t, dir, e.SessionID, briefItemID, time.Minute)
			PrepareSwitch(dir, e)
			d := activeDelivery(dir, e.SessionID)
			endByClear(t, dir, d.Source, false)
			release := func() {}
			if state == cleared {
				release = blockMoves(t, dir)
			}
			if state != "start lost" {
				restartDelivery(t, dir, recoveryID, "clear")
			}
			release()
			endByClear(t, dir, recoveryID, false)
			const third = "cd1c2d3e-aaaa-bbbb-cccc-111122223333"
			var seen audience
			seen.start(t, dir, third, "clear")
			if !strings.Contains(seen.model, d.Text) || !strings.Contains(seen.model, "Parser") {
				t.Fatalf("the third session got %+v", seen)
			}
			wantHeld(t, dir, third, briefItemID)
		})
	}
}

func TestEffectReturnedReachesThePerson(t *testing.T) {
	t.Run("through the mod", func(t *testing.T) {
		dir, d := heldManual(t)
		age(t, dir, d, time.Hour)
		e := claudeEvent(dir, d.Source)
		e.Prompt = "new request"
		if got := PrepareSwitch(dir, e); !strings.Contains(got.Notice, d.Text) || got.Prompt != d.Text {
			t.Errorf("the mod got %+v", got)
		}
		var seen audience
		seen.prompt(t, dir, d.Source, "new request")
		if !strings.Contains(seen.person, d.Text) {
			t.Error("the settings hook dropped the returned prompt")
		}
	})
	t.Run("two at once, first output lost", func(t *testing.T) {
		dir, e := switchEvent(t, "ask")
		PrepareSwitch(dir, e)
		e.Prompt = "queued text"
		PrepareSwitch(dir, e)
		for _, d := range readDeliveries(dir, e.SessionID) {
			age(t, dir, d, time.Hour)
		}
		switchPrompt(t, claudePrompt(dir, e.SessionID, "lost"))
		var seen audience
		seen.start(t, dir, e.SessionID, "resume")
		if !strings.Contains(seen.person, "deliver this once") || !strings.Contains(seen.person, "queued text") {
			t.Fatal(seen.person)
		}
		seen = audience{}
		seen.start(t, dir, e.SessionID, "resume")
		if seen.has("deliver this once") {
			t.Error("shown again after it was written")
		}
	})
}

func claudePrompt(dir, sid, text string) *CloudEvent {
	e := claudeEvent(dir, sid)
	e.Prompt = text
	return e
}

func TestEffectHandoffOutlivesThePrompt(t *testing.T) {
	for _, why := range []string{"expired", "cancelled"} {
		t.Run(why, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			holdRoot(t, dir, e.SessionID, briefItemID, time.Minute)
			d := approvedSwitch(t, dir, e)
			if why == "expired" {
				age(t, dir, d, heldPromptLife+time.Minute)
			} else if err := CancelSwitch(dir, d.Source, d.ID); err != nil {
				t.Fatal(err)
			}
			endByClear(t, dir, d.Source, false)
			var seen audience
			seen.start(t, dir, recoveryID, "clear")
			if !strings.Contains(seen.person, d.Text) || strings.Contains(seen.model, d.Text) {
				t.Fatalf("returned prompt: %+v", seen)
			}
			if !strings.Contains(seen.model, "# Handoff from session") {
				t.Fatalf("the handoff was lost: %q", seen.model)
			}
			wantHeld(t, dir, recoveryID, briefItemID)
		})
	}
}

func TestEffectLaterOrdinaryHandoff(t *testing.T) {
	dir, d := heldManual(t)
	if writeUsageHandoff(dir, d.Source, 500_000) == "" {
		t.Fatal("no handoff")
	}
	endByClear(t, dir, d.Source, false)
	var seen audience
	seen.start(t, dir, recoveryID, "clear")
	if !strings.Contains(seen.model, d.Text) || loadDelivery(dir, d.Source, d.ID).State != owned {
		t.Fatalf("%+v", seen)
	}
}

func TestEffectDeadSourceShowsItsHandoff(t *testing.T) {
	dir, d := heldManual(t)
	endByClear(t, dir, d.Source, false)
	_, hidden := latestHandoff(dir, "next", "", false, time.Now())
	age(t, dir, d, time.Hour)
	_, shown := latestHandoff(dir, "next", "", false, time.Now())
	if hidden || !shown {
		t.Fatalf("pending=%v expired=%v", hidden, shown)
	}
}

func TestEffectColdBelowThreshold(t *testing.T) {
	dir, e := switchEvent(t, "")
	e.TranscriptPath = transcriptAt(t, t.TempDir(), 150_000, time.Now().Add(-2*time.Hour))
	first := switchPrompt(t, e)
	path, _ := sessionFilePath(dir, e.SessionID, usageHandoffFile)
	if first.Decision != "block" || !strings.Contains(first.Reason, path) {
		t.Errorf("first: %+v", first)
	}
	if r := switchPrompt(t, e); r.Decision == "block" || r.SystemMessage != "" {
		t.Errorf("repeat: %+v", r)
	}
	for text, block := range map[string]bool{"/model": false, "[Image #1] hi": true} {
		_, e := switchEvent(t, "")
		e.TranscriptPath = transcriptAt(t, t.TempDir(), 150_000, time.Now().Add(-2*time.Hour))
		e.Prompt = text
		r := switchPrompt(t, e)
		if block != (r.Decision == "block") || !block && !strings.Contains(r.SystemMessage, "units") {
			t.Errorf("%s: %+v", text, r)
		}
	}
}

func TestEffectTextKeptUntilTheTurnEnds(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, d.Source, false)
	var seen audience
	seen.start(t, dir, recoveryID, "clear")
	seen.prompt(t, dir, recoveryID, d.Text)
	if got := loadDelivery(dir, d.Source, d.ID); got.State == delivered || got.Text != d.Text {
		t.Fatalf("erased before the turn: %+v", got)
	}
	seen = audience{}
	seen.start(t, dir, recoveryID, "resume") // Claude died before the turn
	if !strings.Contains(seen.model, d.Text) || !strings.Contains(seen.model, "already shown") {
		t.Fatalf("%+v", seen)
	}
	seen.prompt(t, dir, recoveryID, "continue")
	seen.stop(t, dir, recoveryID)
	if got := loadDelivery(dir, d.Source, d.ID); got.State != delivered || got.Text != "" {
		t.Fatal(got)
	}
}

func TestEffectRefusalShowsTheHeldPrompt(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	endByClear(t, dir, d.Source, false)
	var seen audience
	seen.start(t, dir, recoveryID, "clear")
	r := seen.prompt(t, dir, recoveryID, "something else")
	if r.Decision != "block" || !strings.Contains(r.Reason, d.Text) || !strings.Contains(r.Reason, "wipnote usage keep") {
		t.Fatal(r)
	}
	if r := seen.prompt(t, dir, recoveryID, d.Text); r.Decision == "block" {
		t.Fatal(r)
	}
}

func TestEffectAnotherTabTookTheWork(t *testing.T) {
	dir, d := heldManual(t)
	newest, _ := readHandoffLog(dir)
	consumeHandoff(dir, "tab", newest[d.Source], true, time.Now())
	endByClear(t, dir, d.Source, false)
	var seen audience
	seen.start(t, dir, recoveryID, "clear")
	if !strings.Contains(seen.person, d.Text) || !strings.Contains(seen.person, "tab") {
		t.Fatal(seen.person)
	}
	if r := seen.prompt(t, dir, recoveryID, "continue"); r.Decision == "block" {
		t.Fatal(r)
	}
}

func TestKeepBeforeLostStartResend(t *testing.T) {
	dir, d, seen := freshWith(t, "auto")
	if err := KeepSession(dir, recoveryID); err != nil {
		t.Fatal(err)
	}
	got := seen.prompt(t, dir, recoveryID, d.Text)
	if got.Decision == "block" || strings.Count(seen.model, d.Text) != 1 {
		t.Fatalf("first resend: %+v, model %q", got, seen.model)
	}
	if state := loadDelivery(dir, d.Source, d.ID).State; state != returned {
		t.Fatalf("delivery state %s, want returned", state)
	}
}
