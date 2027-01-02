package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const taskReport = "<task-notification>\n<task-id>b1</task-id>\n</task-notification>"

// The transcript lines follow a live capture of Claude Code 2.1.358.
type line map[string]any

func userLine(turn string, content any) line {
	return line{"type": "user", "promptId": turn, "message": line{"role": "user", "content": content}}
}

func assistantLine(block line) line {
	return line{"type": "assistant", "message": line{"role": "assistant", "model": "m", "content": []line{block}}}
}

func answerLine(text string) line { return assistantLine(line{"type": "text", "text": text}) }

func record(t *testing.T, path string, lines ...line) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		if err := json.NewEncoder(f).Encode(l); err != nil {
			t.Fatal(err)
		}
	}
}

// refused submits text. Our hook lets it through and writes its response, and
// then another plugin refuses it, so the model gets none of it.
func (a *audience) refused(t *testing.T, dir, sid, text string) {
	t.Helper()
	before := a.model
	if r := a.prompt(t, dir, sid, text); r.Decision == "block" {
		t.Fatal(r)
	}
	a.model = before
}

func freshWith(t *testing.T, mode string) (string, delivery, *audience) {
	t.Helper()
	dir, e := switchEvent(t, map[string]string{"auto": "", "manual": "ask"}[mode])
	var d delivery
	if mode == "auto" {
		d = approvedSwitch(t, dir, e)
	} else {
		PrepareSwitch(dir, e)
		d = activeDelivery(dir, e.SessionID)
	}
	endByClear(t, dir, d.Source, false)
	return dir, d, &audience{transcript: filepath.Join(t.TempDir(), "fresh.jsonl")}
}

// Only the turn of a submission confirms it: a background task's turn, a
// command and another prompt's answer all prove nothing.
func TestTurnCannotBeForged(t *testing.T) {
	for _, mode := range []string{"auto", "manual"} {
		for _, proof := range []string{"stop", "model call", "stop without an id"} {
			t.Run(mode+"/"+proof, func(t *testing.T) {
				dir, d, seen := freshWith(t, mode)
				restartDelivery(t, dir, recoveryID, "clear") // its output is lost
				text := map[string]string{"auto": d.Text, "manual": "continue"}[mode]
				seen.refused(t, dir, recoveryID, text)
				seen.prompt(t, dir, recoveryID, taskReport)
				switch proof {
				case "model call":
					record(t, seen.transcript, userLine(seen.turn, taskReport), answerLine("the task ended"))
					seen.prompt(t, dir, recoveryID, taskReport)
				case "stop without an id":
					seen.turn = ""
					fallthrough
				default:
					seen.stop(t, dir, recoveryID)
				}
				if got := loadDelivery(dir, d.Source, d.ID); got.State != owned || got.Text != d.Text {
					t.Fatalf("FORGED: %+v", got)
				}
				if strings.Contains(seen.model, d.Text) {
					t.Fatal("a background turn was given the prompt")
				}
				seen.prompt(t, dir, recoveryID, "go on")
				if !strings.Contains(seen.model, d.Text) {
					t.Fatal("the refused prompt was not attached again")
				}
				seen.stop(t, dir, recoveryID)
				if got := loadDelivery(dir, d.Source, d.ID); got.State != delivered || got.Text != "" {
					t.Fatalf("its own turn did not confirm it: %+v", got)
				}
			})
		}
	}
}

func TestTurnAnswered(t *testing.T) {
	synthetic := answerLine("API error")
	synthetic["isApiErrorMessage"] = true
	side := answerLine("subagent")
	side["isSidechain"] = true
	for name, c := range map[string]struct {
		lines []line
		want  bool
	}{
		"its own answer":    {[]line{userLine("other", "x"), userLine("mine", "y"), answerLine("a")}, true},
		"then another turn": {[]line{userLine("mine", "y"), answerLine("a"), userLine("other", "x")}, true},
		"no answer":         {[]line{answerLine("a"), userLine("mine", "y")}, false},
		"another's answer":  {[]line{userLine("mine", "y"), userLine("other", "x"), answerLine("a")}, false},
		"an error":          {[]line{userLine("mine", "y"), synthetic}, false},
		"a subagent":        {[]line{userLine("mine", "y"), side}, false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.jsonl")
			record(t, path, c.lines...)
			if got := (delivery{State: owned, Turn: "mine"}).evidence(path, ""); got.answered != c.want {
				t.Fatal(got)
			}
		})
	}
}

// Claude Code versions without prompt ids confirm nothing. The prompt then goes
// back to the person after ten minutes instead of being attached for ever.
func TestTurnWithoutIDs(t *testing.T) {
	dir, d, seen := freshWith(t, "manual")
	seen.start(t, dir, recoveryID, "clear")
	switchPrompt(t, claudePrompt(dir, recoveryID, "continue"))
	thresholdStop(t, claudeEvent(dir, recoveryID))
	if got := loadDelivery(dir, d.Source, d.ID); got.State != owned {
		t.Fatal(got)
	}
	age(t, dir, d, 11*time.Minute)
	r := switchPrompt(t, claudePrompt(dir, recoveryID, "next"))
	if !strings.Contains(r.SystemMessage, d.Text) || !strings.Contains(r.SystemMessage, "Check there") {
		t.Fatal(r)
	}
}

// keep runs `wipnote usage keep` in sid. The command test covers the rest.
func keep(t *testing.T, dir, sid string) {
	t.Helper()
	if err := KeepSession(dir, sid); err != nil {
		t.Fatal(err)
	}
}

// reopened ends sid once more in another terminal, without a /clear.
func reopened(t *testing.T, dir, sid string) {
	t.Helper()
	record(t, filepath.Join(sessionDirFor(dir, sid), SessionEndNoteFile),
		line{"session_id": sid, "reason": "prompt_input_exit", "ended_at": time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)})
}

func TestBlockNeverOutlivesItsRecord(t *testing.T) {
	t.Run("unconfirmed clear", func(t *testing.T) {
		for _, way := range []string{"now", "keep", "three days"} {
			dir, d := heldManual(t)
			endByClear(t, dir, d.Source, false)
			reopened(t, dir, d.Source)
			var seen audience
			if way == "keep" {
				keep(t, dir, recoveryID)
			} else if way == "three days" {
				age(t, dir, d, 72*time.Hour)
			}
			if r := seen.prompt(t, dir, recoveryID, "hello"); r.Decision == "block" {
				t.Errorf("%s: %s", way, r.Reason)
			}
			if !strings.Contains(seen.person, d.Text) {
				t.Errorf("%s: nobody was told: %q", way, seen.person)
			}
			if got := loadDelivery(dir, d.Source, d.ID).State; (way == "now") != (got == held) {
				t.Errorf("%s: %s", way, got)
			}
		}
	})
	// Each case ends in a session whose next prompt is refused.
	blocked := map[string]func(*testing.T) (string, string, delivery){
		"move failed": func(t *testing.T) (string, string, delivery) {
			dir, d, seen := freshWith(t, "manual")
			blockMoves(t, dir)
			seen.start(t, dir, recoveryID, "clear")
			return dir, recoveryID, d
		},
		"waits for its text": func(t *testing.T) (string, string, delivery) {
			dir, d, seen := freshWith(t, "auto")
			seen.start(t, dir, recoveryID, "clear")
			return dir, recoveryID, d
		},
		"away, in the source": func(t *testing.T) (string, string, delivery) {
			dir, d, seen := freshWith(t, "manual")
			seen.start(t, dir, recoveryID, "clear")
			return dir, d.Source, d
		},
	}
	for name, set := range blocked {
		for _, way := range []string{"keep here", "ten minutes", "store is read-only"} {
			t.Run(name+"/"+way, func(t *testing.T) { checkRelease(t, way, set) })
		}
	}
}

func checkRelease(t *testing.T, way string, set func(*testing.T) (string, string, delivery)) {
	dir, sid, d := set(t)
	var seen audience
	if sid == d.Source {
		seen.transcript = d.Transcript
	}
	r := seen.prompt(t, dir, sid, "hello")
	if r.Decision != "block" || !strings.Contains(r.Reason, "wipnote usage keep") || !strings.Contains(r.Reason, d.Text) {
		t.Fatalf("expected a refusal that names the way out: %+v", r)
	}
	switch way {
	case "keep here":
		keep(t, dir, sid)
	case "ten minutes":
		age(t, dir, d, 11*time.Minute)
	case "store is read-only":
		age(t, dir, d, 11*time.Minute)
		lockStore(t, dir, d)
	}
	if r := seen.prompt(t, dir, sid, "hello"); r.Decision == "block" {
		t.Fatalf("still refused: %s", r.Reason)
	}
}

// A refusal that is meant to come once must end even when the store cannot
// record that it came.
func TestOneTimeRefusalsEnd(t *testing.T) {
	t.Run("just sent", func(t *testing.T) {
		dir, d, seen := freshWith(t, "auto")
		seen.start(t, dir, recoveryID, "clear")
		seen.prompt(t, dir, recoveryID, d.Text)
		age(t, dir, d, 11*time.Minute)
		lockStore(t, dir, d)
		if r := seen.prompt(t, dir, recoveryID, d.Text); r.Decision == "block" {
			t.Fatal(r.Reason)
		}
	})
	t.Run("taken back", func(t *testing.T) {
		dir, d, seen := freshWith(t, "auto")
		seen.start(t, dir, recoveryID, "clear")
		if err := CancelSwitch(dir, d.Source, d.ID); err != nil {
			t.Fatal(err)
		}
		again := claudePrompt(dir, recoveryID, d.Text)
		for range 2 { // the response is never written, so nothing records it
			if r := switchPrompt(t, again); r.Decision != "block" {
				t.Fatal("the mod may be submitting it")
			}
		}
		age(t, dir, d, 11*time.Minute)
		if r := switchPrompt(t, again); r.Decision == "block" {
			t.Fatal(r.Reason)
		}
	})
}

// lockStore makes every change of a record fail.
func lockStore(t *testing.T, dir string, d delivery) {
	t.Helper()
	queue := filepath.Join(deliveryDir(dir, d.Source), "queue.lock")
	_ = os.Remove(queue)
	if err := os.Mkdir(queue, 0o700); err != nil {
		t.Fatal(err)
	}
}

// Keep typed in the fresh session takes back a prompt the model already has.
func TestKeepAfterTheStartWasShown(t *testing.T) {
	dir, d, seen := freshWith(t, "manual")
	seen.start(t, dir, recoveryID, "clear")
	keep(t, dir, recoveryID)
	seen.model = ""
	seen.prompt(t, dir, recoveryID, "continue")
	if got := loadDelivery(dir, d.Source, d.ID); got.State != returned || !strings.Contains(seen.person, d.Text) || !strings.Contains(seen.model, "taken back") {
		t.Fatalf("%+v %+v", got, seen)
	}
}

// A prompt that was taken back stays back. The model may hold its text already,
// so each turn tells it until one of those turns is known to have run.
func TestTakenBackIsFinal(t *testing.T) {
	for _, why := range []string{"keep", "expired"} {
		for _, first := range []string{"prompt", "stop", "report", "refused", "resume"} {
			t.Run(why+"/"+first, func(t *testing.T) { checkTakenBack(t, why, first) })
		}
	}
}

func checkTakenBack(t *testing.T, why, first string) {
	dir, d, fresh := freshWith(t, "manual")
	fresh.start(t, dir, recoveryID, "clear")
	if !strings.Contains(fresh.model, d.Text) {
		t.Fatal("the start did not show the prompt")
	}
	source := &audience{transcript: d.Transcript}
	if why == "keep" {
		keep(t, dir, d.Source)
	} else {
		age(t, dir, d, 11*time.Minute)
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

func longPrompt(n int) string {
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(uuid.NewString() + " is one line of a long request\n")
	}
	return b.String()[:n-7] + "THE END"
}

func TestLongPromptIsNeverCutSilently(t *testing.T) {
	for _, n := range []int{1000, 4500, 7000, 7500, 7600, 9000, 20000} {
		t.Run(strconv.Itoa(n), func(t *testing.T) { checkLong(t, n) })
	}
}

func checkLong(t *testing.T, n int) {
	dir, e := switchEvent(t, "ask")
	e.Prompt = longPrompt(n)
	PrepareSwitch(dir, e)
	d := activeDelivery(dir, e.SessionID)
	endByClear(t, dir, d.Source, false)
	seen := &audience{transcript: filepath.Join(t.TempDir(), "fresh.jsonl")}
	for _, hook := range []string{"start", "prompt"} {
		seen.model, seen.person = "", ""
		if hook == "start" {
			seen.start(t, dir, recoveryID, "clear")
		} else {
			seen.prompt(t, dir, recoveryID, "continue")
		}
		text := strings.Index(seen.model, d.Text[:30])
		if hook == "prompt" && text < 0 {
			return // it was shown in full at the start
		}
		whole := strings.Contains(seen.model, d.Text)
		at := strings.Index(seen.model, d.textPath(dir))
		if !whole && (at < 0 || at > text || !strings.Contains(seen.model, "shortened")) {
			t.Fatalf("%s: cut without saying where the rest is: path at %d, text at %d", hook, at, text)
		}
		if !whole && !(strings.Contains(seen.person, "shortened") && strings.Contains(seen.person, d.textPath(dir))) {
			t.Fatalf("%s: the person was told %q", hook, seen.person)
		}
		if !strings.Contains(seen.model, "andoff") {
			t.Errorf("%s: no handoff", hook)
		}
		if whole {
			continue
		}
		if data, err := os.ReadFile(d.textPath(dir)); err != nil || string(data) != d.Text {
			t.Fatal("the full text is not at that path", err)
		}
	}
	checkLongRead(t, dir, d, seen)
}

// checkLongRead runs the turns of a shortened prompt. Only reading all of the
// file, in a turn of its own, ends the delivery.
func checkLongRead(t *testing.T, dir string, d delivery, seen *audience) {
	t.Helper()
	still := func(why string) {
		t.Helper()
		if got := loadDelivery(dir, d.Source, d.ID); got.State != owned || got.Text != d.Text {
			t.Fatalf("erased %s: %+v", why, got.State)
		}
	}
	seen.stop(t, dir, recoveryID)
	still("before the model read it")
	read := func(part string) {
		id := uuid.NewString()
		record(t, seen.transcript, userLine(seen.turn, "continue"),
			assistantLine(line{"type": "tool_use", "id": id, "name": "Read", "input": line{"file_path": d.textPath(dir)}}),
			userLine(seen.turn, []line{{"type": "tool_result", "tool_use_id": id, "content": part}}), answerLine("ok"))
	}
	lines := strings.SplitAfter(d.Text, "\n")
	half := len(lines) / 2
	number := func(ls []string) string { return "     1\t" + strings.Join(ls, "     2\t") }
	read(number(lines[:half]))
	seen.stop(t, dir, recoveryID)
	still("after half of it was read")
	read(number(lines[half:]))
	seen.stop(t, dir, recoveryID)
	if got := loadDelivery(dir, d.Source, d.ID); got.State != delivered || got.Text != "" {
		t.Fatalf("read in full, and still %s", got.State)
	}
	if _, err := os.Stat(d.textPath(dir)); err == nil {
		t.Fatal("the copy outlived the record's text")
	}
}

// A response that lost the prompt to the size limit acknowledges nothing.
func TestCutResponseRedeemsNothing(t *testing.T) {
	dir, d, seen := freshWith(t, "manual")
	r := restartDelivery(t, dir, recoveryID, "clear")
	r.AdditionalContext = strings.Repeat("rules ", 2000) + r.AdditionalContext
	seen.write(t, "SessionStart", r)
	if got := loadDelivery(dir, d.Source, d.ID); got.Written {
		t.Fatal(got)
	}
	// Nor does one whose prompt another check refused.
	r = restartDelivery(t, dir, recoveryID, "clear")
	r.Decision = "block"
	seen.write(t, "UserPromptSubmit", r)
	if got := loadDelivery(dir, d.Source, d.ID); got.Written {
		t.Fatal(got)
	}
}
