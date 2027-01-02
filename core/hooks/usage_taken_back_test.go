package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// failed is a turn that ended with an API error, so it has no Stop.
func (a *audience) failed(t *testing.T, text string) {
	t.Helper()
	failure := answerLine("API error")
	failure["isApiErrorMessage"] = true
	record(t, a.transcript, userLine(a.turn, text), failure)
	a.turn = uuid.NewString() // a later Stop is of another turn
}

// A prompt that was taken back stays back. The model may hold its text already,
// so each turn tells it until one of those turns is known to have run.
func TestTakenBackIsFinal(t *testing.T) {
	for _, mode := range []string{"auto", "manual"} {
		for _, start := range []string{"written", "lost"} {
			for _, why := range []string{"keep", "expired"} {
				for _, first := range []string{"prompt", "stop", "report", "refused", "resume"} {
					t.Run(strings.Join([]string{mode, start, why, first}, "/"), func(t *testing.T) { checkTakenBack(t, mode, start, why, first) })
				}
			}
		}
	}
}

// heldByModel lets the fresh session get the prompt, and its turn is not
// confirmed.
func heldByModel(t *testing.T, mode, start string) (string, delivery, *audience) {
	t.Helper()
	dir, d, fresh := freshWith(t, mode)
	if start == "lost" {
		restartDelivery(t, dir, recoveryID, "clear")
	} else {
		fresh.start(t, dir, recoveryID, "clear")
	}
	if mode == "auto" { // the mod submits it
		fresh.prompt(t, dir, recoveryID, d.Text)
		fresh.failed(t, d.Text)
	}
	if start == "written" && !strings.Contains(fresh.model, d.Text) {
		t.Fatal("the model never got the prompt")
	}
	return dir, d, fresh
}

func checkTakenBack(t *testing.T, mode, start, why, first string) {
	dir, d, fresh := heldByModel(t, mode, start)
	source := &audience{transcript: d.Transcript}
	if why == "keep" {
		keep(t, dir, d.Source)
	} else {
		age(t, dir, d, heldPromptLife+time.Minute)
	}
	// "go on" first returns it. The same text then runs in the source.
	if r := source.prompt(t, dir, d.Source, "go on"); r.Decision == "block" {
		t.Fatal(r)
	}
	if !strings.Contains(source.person, "Check there before") {
		t.Errorf("the source does not say that the fresh session has the text: %q", source.person)
	}
	switch first {
	case "stop":
		fresh.stop(t, dir, recoveryID)
	case "report":
		fresh.model = ""
		fresh.prompt(t, dir, recoveryID, taskReport)
		if !strings.Contains(fresh.model, "taken back") {
			t.Error("a background turn can still run it")
		}
	case "refused":
		fresh.refused(t, dir, recoveryID, "continue")
		fresh.prompt(t, dir, recoveryID, "/model") // starts no turn
	case "resume":
		fresh.start(t, dir, recoveryID, "resume")
	}
	fresh.model = ""
	fresh.prompt(t, dir, recoveryID, "continue")
	if !strings.Contains(fresh.model, "taken back") || strings.Contains(fresh.model, d.Text) {
		t.Fatalf("the model was told %q", fresh.model)
	}
	fresh.stop(t, dir, recoveryID)
	fresh.model = ""
	fresh.prompt(t, dir, recoveryID, "more")
	if strings.Contains(fresh.model, "taken back") {
		t.Error("told again after that turn ran")
	}
	if got := loadDelivery(dir, d.Source, d.ID); got.State != returned {
		t.Fatal(got)
	}
}

// Sending the returned text again is a new request, and the model is not told
// to ignore it. The source still hears where else the text is.
func TestTakenBackThenSentAgain(t *testing.T) {
	dir, d, fresh := freshWith(t, "manual")
	fresh.start(t, dir, recoveryID, "clear")
	keep(t, dir, d.Source)
	source := &audience{transcript: d.Transcript}
	e := claudePrompt(dir, d.Source, d.Text)
	e.TranscriptPath = d.Transcript
	PrepareSwitch(dir, e) // the mod asks first, and has no place for the warning
	source.prompt(t, dir, d.Source, d.Text)
	if !strings.Contains(source.person, "Check there before") {
		t.Errorf("no warning: %q", source.person)
	}
	fresh.model = ""
	fresh.prompt(t, dir, recoveryID, d.Text)
	fresh.stop(t, dir, recoveryID)
	fresh.prompt(t, dir, recoveryID, "more")
	if strings.Contains(fresh.model, "taken back") {
		t.Fatal(fresh.model)
	}
}

// A resend ends the notice only when it is known to have reached the model.
// Another plugin can refuse it after our hook let it through.
func TestRefusedResendKeepsTheNotice(t *testing.T) {
	dir, d, fresh := freshWith(t, "manual")
	fresh.start(t, dir, recoveryID, "clear")
	keep(t, dir, recoveryID)
	fresh.refused(t, dir, recoveryID, d.Text)
	fresh.model = ""
	fresh.prompt(t, dir, recoveryID, "continue")
	if !strings.Contains(fresh.model, "taken back") {
		t.Fatalf("the model was told %q", fresh.model)
	}
	fresh.prompt(t, dir, recoveryID, d.Text)
	record(t, fresh.transcript, userLine(fresh.turn, d.Text)) // accepted, then Esc
	fresh.model = ""
	fresh.prompt(t, dir, recoveryID, "continue")
	if strings.Contains(fresh.model, "taken back") {
		t.Fatal("the person asked for it again, and the model is told to leave it")
	}
}

// stamped gives a line the time that Claude Code writes on it.
func stamped(l line, at time.Time) line {
	l["timestamp"] = at.UTC().Format(time.RFC3339Nano)
	return l
}

// older acts like a Claude Code version that sends no prompt_id.
func (a *audience) older(t *testing.T, dir, text string) *HookResult {
	t.Helper()
	r := switchPrompt(t, claudePrompt(dir, recoveryID, text))
	a.write(t, "UserPromptSubmit", r)
	a.turn = ""
	return r
}

// After ten minutes the turn that works on the prompt can still be running, or
// has just ended without a proof. Neither may be told to stop.
func TestLongTurnIsNotTakenBack(t *testing.T) {
	for _, c := range []string{"its file was read by a subagent", "no prompt id"} {
		t.Run(c, func(t *testing.T) {
			dir, e := switchEvent(t, "ask")
			if c != "no prompt id" {
				e.Prompt = longPrompt(9000)
			}
			PrepareSwitch(dir, e)
			d := activeDelivery(dir, e.SessionID)
			endByClear(t, dir, d.Source, false)
			fresh := &audience{}
			fresh.start(t, dir, recoveryID, "clear")
			if c == "no prompt id" {
				fresh.older(t, dir, "continue")
			} else {
				fresh.prompt(t, dir, recoveryID, "continue")
			}
			age(t, dir, d, heldPromptLife+time.Minute)
			fresh.stop(t, dir, recoveryID)
			if !strings.Contains(fresh.person, "Check there before") {
				t.Errorf("the person was told %q", fresh.person)
			}
			fresh.model = ""
			fresh.prompt(t, dir, recoveryID, "now the tests")
			if strings.Contains(fresh.model, "taken back") {
				t.Fatal("work that was done is called taken back")
			}
		})
	}
}

// Another event, in either session, comes while the prompt's turn still runs.
func TestRunningTurnDoesNotExpire(t *testing.T) {
	for _, ids := range []bool{true, false} {
		for _, from := range []string{"source", "fresh"} {
			name := from + map[bool]string{true: "", false: " without ids"}[ids]
			t.Run(name, func(t *testing.T) { checkRunning(t, ids, from) })
		}
	}
}

func checkRunning(t *testing.T, ids bool, from string) {
	dir, d, fresh := freshWith(t, "auto")
	fresh.start(t, dir, recoveryID, "clear")
	begin := stamped(userLine("", d.Text), time.Now().Add(time.Second))
	if ids {
		fresh.prompt(t, dir, recoveryID, d.Text)
		begin["promptId"] = fresh.turn
	} else {
		fresh.older(t, dir, d.Text)
		delete(begin, "promptId")
	}
	record(t, fresh.transcript, stamped(clearLine(), time.Now()), begin)
	record(t, fresh.transcript, requestLines()...)
	age(t, dir, d, heldPromptLife+time.Minute)
	if from == "source" {
		source := &audience{transcript: d.Transcript}
		source.start(t, dir, d.Source, "resume")
		if r := source.prompt(t, dir, d.Source, "go on"); r.Decision == "block" {
			t.Fatal("a refusal without an end", r)
		}
	} else if ids {
		e := claudePrompt(dir, recoveryID, taskReport)
		e.PromptID, e.TranscriptPath = uuid.NewString(), fresh.transcript
		fresh.write(t, "UserPromptSubmit", switchPrompt(t, e))
	} else {
		fresh.older(t, dir, "and the tests")
	}
	if got := loadDelivery(dir, d.Source, d.ID); got.State != owned {
		t.Fatalf("returned while its turn runs: %+v", got)
	}
	if from == "fresh" {
		fresh.stop(t, dir, recoveryID)
		if got := loadDelivery(dir, d.Source, d.ID); !got.terminal() || strings.Contains(fresh.model, "taken back") {
			t.Fatalf("%+v %q", got, fresh.model)
		}
		return
	}
	// A session that was killed leaves its turn open for ever.
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(fresh.transcript, old, old); err != nil {
		t.Fatal(err)
	}
	source := &audience{transcript: d.Transcript}
	source.prompt(t, dir, d.Source, "go on")
	if !strings.Contains(source.person, d.Text) {
		t.Fatal("the text stays with a dead session")
	}
}

// Without an id, the Stop of a background report says nothing about the prompt.
// Its turn was interrupted, or another plugin refused it, so the model may hold
// the text and has to hear that it was taken back.
func TestReportIsNotThePromptsTurn(t *testing.T) {
	for _, c := range []string{"interrupted", "interrupted without a trace", "refused"} {
		t.Run(c, func(t *testing.T) {
			dir, d, fresh := freshWith(t, "manual")
			fresh.start(t, dir, recoveryID, "clear")
			fresh.older(t, dir, "continue")
			at := time.Now()
			if c != "refused" {
				record(t, fresh.transcript, stamped(userLine("", "continue"), at))
			}
			if c == "interrupted" {
				record(t, fresh.transcript, stamped(userLine("", "[Request interrupted by user]"), at))
			}
			fresh.older(t, dir, taskReport)
			record(t, fresh.transcript, stamped(userLine("", taskReport), at.Add(time.Second)), answerLine("the task ended"))
			fresh.stop(t, dir, recoveryID)
			age(t, dir, d, heldPromptLife+time.Minute)
			fresh.model = ""
			fresh.older(t, dir, "continue")
			if !strings.Contains(fresh.model, "taken back") {
				t.Fatalf("the model was told %q", fresh.model)
			}
		})
	}
}

// A crash between the save and the removal leaves a copy. The next hook in
// either session removes it.
func TestLeftoverCopyIsRemoved(t *testing.T) {
	for _, from := range []string{"source", "fresh"} {
		t.Run(from, func(t *testing.T) {
			dir, d, fresh := freshWith(t, "manual")
			fresh.start(t, dir, recoveryID, "clear")
			fresh.prompt(t, dir, recoveryID, "continue")
			index := filepath.Join(sessionDirFor(dir, recoveryID), "incoming-delivery")
			data, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			fresh.stop(t, dir, recoveryID)
			for path, text := range map[string]string{index: string(data), d.textPath(dir): d.Text} {
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			sid := map[string]string{"source": d.Source, "fresh": recoveryID}[from]
			new(audience).stop(t, dir, sid)
			if _, err := os.Stat(d.textPath(dir)); err == nil {
				t.Fatal("the copy is still there")
			}
		})
	}
}
