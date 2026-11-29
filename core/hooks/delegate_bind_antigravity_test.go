package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// agyWorkerPrompt parses the PreInvocation payload recorded from agy 1.5.20
// (paths and the conversation id replaced) and points it at project.
func agyWorkerPrompt(t *testing.T, project string) *CloudEvent {
	t.Helper()
	ev, err := ParseEventForHarness(HarnessAntigravity, readAgyFixture(t, "agy-1.5.20-preinvocation.json"))
	if err != nil {
		t.Fatal(err)
	}
	ev.CWD = project
	return ev
}

const agyWorkerSID = "11111111-2222-3333-4444-555555555555"

// feat-5b7d42f2: an agy worker has no SessionStart handler, so its first
// prompt hook writes the bind, and the prompt event follows it.
func TestBindAntigravityWorker_FirstPromptBinds(t *testing.T) {
	run := "dlg-0123456789ab"
	project, dir := delegateEndProject(t, run)
	t.Setenv(DelegateRunEnv, run)
	ev := agyWorkerPrompt(t, project)
	if ev.SessionID != agyWorkerSID {
		t.Fatalf("SessionID = %q, want the conversation id", ev.SessionID)
	}
	recordDelegatePrompt(ev, project, ev.SessionID)
	lines := readDelegateLines(t, filepath.Join(dir, "events-"+agyWorkerSID+".ndjson"))
	if len(lines) != 2 || lines[0]["kind"] != "session_start" || lines[1]["kind"] != "prompt" {
		t.Fatalf("want session_start then prompt, got %v", lines)
	}
	if lines[0]["sid"] != agyWorkerSID || lines[0]["run"] != run {
		t.Fatalf("the bind names the wrong session or run: %v", lines[0])
	}
}

// A later prompt of the same conversation must not bind again.
func TestBindAntigravityWorker_LaterPromptDoesNotBindAgain(t *testing.T) {
	run := "dlg-0123456789ab"
	project, dir := delegateEndProject(t, run)
	t.Setenv(DelegateRunEnv, run)
	ev := agyWorkerPrompt(t, project)
	for range 3 {
		recordDelegatePrompt(ev, project, ev.SessionID)
	}
	binds := 0
	for _, l := range readDelegateLines(t, filepath.Join(dir, "events-"+agyWorkerSID+".ndjson")) {
		if l["kind"] == "session_start" {
			binds++
		}
	}
	if binds != 1 {
		t.Fatalf("want one bind for three prompts, got %d", binds)
	}
}

// Outside a worker, and for a harness with its own SessionStart hook, the
// prompt hook writes no bind.
func TestBindAntigravityWorker_OnlyAnAgyWorkerBinds(t *testing.T) {
	run := "dlg-0123456789ab"
	project, dir := delegateEndProject(t, run)
	events := filepath.Join(dir, "events-"+agyWorkerSID+".ndjson")

	t.Setenv(DelegateRunEnv, "")
	ev := agyWorkerPrompt(t, project)
	bindAntigravityWorker(ev, project, ev.SessionID)
	if _, err := os.Stat(events); !os.IsNotExist(err) {
		t.Fatalf("no run variable: want no events file, got err %v", err)
	}

	t.Setenv(DelegateRunEnv, run)
	claude := &CloudEvent{SessionID: agyWorkerSID, CWD: project, Harness: HarnessClaude}
	bindAntigravityWorker(claude, project, claude.SessionID)
	if _, err := os.Stat(events); !os.IsNotExist(err) {
		t.Fatalf("a Claude prompt must not bind here, got err %v", err)
	}
}

// agy fires PreInvocation before every model call. Four hooks of one task
// are one turn start, and the next task after a Stop starts a second turn.
func TestRecordDelegatePrompt_OnePromptPerAgyTurn(t *testing.T) {
	project, runDir, mail := delegateWorker(t)
	ev := agyWorkerPrompt(t, project)
	kinds := func() (out []string) {
		for _, l := range readDelegateLines(t, filepath.Join(runDir, "events-"+agyWorkerSID+".ndjson")) {
			if k := l["kind"]; k == "prompt" || k == "stop" {
				out = append(out, k.(string))
			}
		}
		return out
	}
	postInbox(t, mail, 1, "msg-0000000000000001", "task")
	for range 4 {
		recordDelegatePrompt(ev, project, ev.SessionID)
	}
	if got := kinds(); len(got) != 1 {
		t.Fatalf("four model calls of one task: turn events %v, want one prompt", got)
	}
	if _, err := os.Stat(filepath.Join(mail, "ack", "msg-0000000000000001")); err != nil {
		t.Fatalf("the first prompt acks the task: %v", err)
	}
	RecordDelegateEvent(project, DelegateEvent{Kind: "stop", SID: ev.SessionID})
	postInbox(t, mail, 2, "msg-0000000000000002", "task")
	recordDelegatePrompt(ev, project, ev.SessionID)
	recordDelegatePrompt(ev, project, ev.SessionID)
	if got := kinds(); len(got) != 3 || got[2] != "prompt" {
		t.Fatalf("turn events %v, want prompt, stop, prompt", got)
	}
}

// A turn that ended with no Stop hook must not hide the next task's start.
func TestRecordDelegatePrompt_NewTaskStartsATurnWithoutAStop(t *testing.T) {
	project, runDir, mail := delegateWorker(t)
	ev := agyWorkerPrompt(t, project)
	postInbox(t, mail, 1, "msg-0000000000000001", "task")
	recordDelegatePrompt(ev, project, ev.SessionID)
	postInbox(t, mail, 2, "msg-0000000000000002", "task")
	recordDelegatePrompt(ev, project, ev.SessionID)
	prompts := 0
	for _, l := range readDelegateLines(t, filepath.Join(runDir, "events-"+agyWorkerSID+".ndjson")) {
		if l["kind"] == "prompt" {
			prompts++
		}
	}
	if prompts != 2 {
		t.Fatalf("want a prompt per task, got %d", prompts)
	}
}
