package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/spawnqueue"
)

const crashText = "recover me"

// TestRecoveryCrashChild brings one record to a state and is then killed.
func TestRecoveryCrashChild(t *testing.T) {
	target := os.Getenv("TEST_FRESH_DELIVERY_CRASH")
	if target == "" {
		return
	}
	dir := os.Getenv("TEST_FRESH_DELIVERY_DIR")
	e := resumeEvent(dir)
	e.Prompt, e.TranscriptPath = crashText, os.Getenv("TEST_FRESH_DELIVERY_TRANSCRIPT")
	r := PrepareSwitch(dir, e)
	state, manual := strings.TrimSuffix(target, " manual"), strings.HasSuffix(target, " manual")
	if state != held {
		if got := MaySwitch(dir, e.SessionID, e.SessionID, r.ID); got.Action != "switch" {
			t.Fatal(got)
		}
	}
	if manual {
		if err := WithdrawSwitch(dir, e.SessionID, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if state == returned {
		if err := CancelSwitch(dir, e.SessionID, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if crashBound(state) {
		crashFresh(t, dir, state)
	}
	want := state
	if state == "sent" || state == "lost" {
		want = owned
	}
	if d := readDeliveries(dir, ledgerTestSessionID); len(d) != 1 || d[0].State != want {
		t.Fatal(d)
	}
	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	// Kill can return before signal delivery. Only the parent judges the exit.
	time.Sleep(time.Hour)
}

// crashFresh clears the source and lets the fresh session get as far as state.
func crashFresh(t *testing.T, dir, state string) {
	t.Helper()
	endByClear(t, dir, ledgerTestSessionID, false)
	if state == cleared {
		blockMoves(t, dir)
	}
	restartDelivery(t, dir, recoveryID, "clear") // killed before its output
	var seen audience
	switch state {
	case "sent", delivered:
		seen.prompt(t, dir, recoveryID, crashText)
	case "lost": // killed between the record and the output
		switchPrompt(t, claudePrompt(dir, recoveryID, crashText))
	}
	if state == delivered {
		seen.stop(t, dir, recoveryID)
	}
}

func crashBound(state string) bool { return state != held && state != approved && state != returned }

var crashStates = []string{held, held + " manual", approved, cleared, cleared + " manual", owned, owned + " manual", "sent", "sent manual", "lost", "lost manual", delivered, returned}

// Every hook and the poll get to be the first to run after each crash. Then the
// person goes on, and the prompt must reach the model or the person, once.
func TestRecoveryCrash(t *testing.T) {
	old := startGrace
	startGrace = 0
	t.Cleanup(func() { startGrace = old })
	for _, state := range crashStates {
		for _, first := range []string{"source resume", "source stop", "source prompt", "fresh start", "fresh prompt", "fresh stop", "fresh poll", "third start"} {
			t.Run(state+"/"+first, func(t *testing.T) { checkCrash(t, state, first) })
		}
	}
}

func crash(t *testing.T, state string) (string, delivery) {
	t.Helper()
	dir, e := switchEvent(t, "")
	cmd := exec.Command(os.Args[0], "-test.run=^TestRecoveryCrashChild$")
	cmd.Env = append(os.Environ(), "TEST_FRESH_DELIVERY_CRASH="+state, "TEST_FRESH_DELIVERY_DIR="+dir, "TEST_FRESH_DELIVERY_TRANSCRIPT="+e.TranscriptPath)
	if data, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != -1 {
		t.Fatalf("%s: %s %v", state, data, err)
	}
	_ = os.Remove(filepath.Join(dir, ".wipnote", "delegate", spawnqueue.FileName))
	return dir, readDeliveries(dir, e.SessionID)[0]
}

func checkCrash(t *testing.T, state, first string) {
	// The child's hooks run under this test process, the fresh session's under
	// the same Claude process. One name stands for it on both sides.
	t.Setenv("TEST_SWITCH_HARNESS", "crash-terminal")
	harness := switchHarness
	t.Cleanup(func() { switchHarness = harness })
	switchHarness = crashHarness
	dir, d := crash(t, state)
	bound := crashBound(strings.TrimSuffix(state, " manual"))
	side, hook, _ := strings.Cut(first, " ")
	var seen audience
	sid := map[string]string{"source": d.Source, "fresh": recoveryID, "third": "cd1c2d3e-aaaa-bbbb-cccc-111122223333"}[side]
	if side != "source" && !bound {
		endByClear(t, dir, d.Source, false)
	}
	if side == "fresh" {
		seen.turn = d.Turn // the turn that was running when it was killed
	}
	if side == "third" {
		endByClear(t, dir, recoveryID, false)
	}
	runCrashHook(t, dir, sid, hook, side == "fresh" && bound, d, &seen)
	got := loadDelivery(dir, d.Source, d.ID)
	if !got.terminal() && got.Text != crashText || got.ID != d.ID {
		t.Fatalf("text lost after the first hook: %+v", got)
	}
	if side == "source" {
		age(t, dir, d, time.Hour) // the destination never runs again
		if r := seen.prompt(t, dir, sid, "go on"); r.Decision == "block" {
			t.Fatalf("source blocked: %+v", r)
		}
	} else {
		if r := seen.prompt(t, dir, sid, "go on"); r.Decision == "block" {
			if !strings.Contains(r.Reason, crashText) {
				t.Fatalf("a refusal that explains nothing: %+v", r)
			}
			seen.prompt(t, dir, sid, crashText)
		}
		seen.stop(t, dir, sid)
	}
	if state == "sent" && first == "fresh stop" || state == "sent manual" && first == "fresh stop" {
		if got.State != delivered {
			t.Fatalf("a written prompt and a finished turn: %+v", got)
		}
		return
	}
	checkCrashEnd(t, dir, state, loadDelivery(dir, d.Source, d.ID), &seen)
}

func crashHarness() (string, bool) {
	name := os.Getenv("TEST_SWITCH_HARNESS")
	return name, name != ""
}

func init() {
	if os.Getenv("TEST_FRESH_DELIVERY_CRASH") != "" {
		switchHarness = crashHarness
	}
}

func runCrashHook(t *testing.T, dir, sid, hook string, resumed bool, d delivery, seen *audience) {
	t.Helper()
	switch hook {
	case "resume":
		seen.start(t, dir, sid, "resume")
	case "start":
		source := "clear"
		if resumed {
			source = "resume"
		}
		seen.start(t, dir, sid, source)
	case "stop":
		seen.stop(t, dir, sid)
	case "prompt":
		seen.prompt(t, dir, sid, "first")
	case "poll":
		got := DeliveryStatus(dir, sid, d.Source, d.ID)
		if got.Action == "claimed" {
			seen.prompt(t, dir, sid, got.Prompt)
		}
		seen.person += got.Notice
	}
}

func checkCrashEnd(t *testing.T, dir, state string, d delivery, seen *audience) {
	t.Helper()
	if !d.terminal() {
		t.Fatalf("no way out: %+v", d)
	}
	if state == delivered {
		if seen.has(crashText) {
			t.Fatalf("a finished prompt came back: %+v", seen)
		}
		return
	}
	if !seen.has(crashText) {
		t.Fatalf("nobody got the prompt: %+v\n%+v", d, seen)
	}
	sent := strings.HasPrefix(state, "sent") || strings.HasPrefix(state, "lost")
	runs := strings.Count(seen.model, crashText)
	marks := strings.Count(seen.model, "already shown")
	if runs > 0 && (runs-marks > 1 || sent && marks != runs) {
		t.Fatalf("%d unmarked copies reached the model: %s", runs-marks, seen.model)
	}
	if d.State == returned && sent && !strings.Contains(seen.person, "Check there before") {
		t.Fatalf("a sent prompt was returned as unsent: %s", seen.person)
	}
	before := d
	var again audience
	again.start(t, dir, d.Source, "resume")
	if next := loadDelivery(dir, d.Source, d.ID); next.State != before.State {
		t.Fatal("a finished record changed")
	}
}
