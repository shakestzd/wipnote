package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Claude fires PostToolUse for a background shell when the
// shell starts. Its real end is the task-notification in the transcript, or
// a TaskStop call, which sends no notification.

// quotedStart is Claude's own text for a background start. A command that
// prints it, such as cat of a log, started nothing.
const quotedStart = "Command running in background with ID: b3. Output is being written to: /tmp/b3.output"

// kindsOf lists the event kinds of the lines for one tool call, or all of
// them when toolUseID is empty.
func kindsOf(lines []map[string]any, toolUseID string) []string {
	var out []string
	for _, l := range lines {
		if toolUseID == "" || l["tool_use_id"] == toolUseID {
			out = append(out, l["kind"].(string))
		}
	}
	return out
}

func workerEvent(e *CloudEvent) *CloudEvent {
	e.SessionID = "sid-1"
	return e
}

func TestDelegateShell_BackgroundPostToolUseIsMarked(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	bash := func(id string, in, res map[string]any) *CloudEvent {
		return workerEvent(claudePost(project, "Bash", id, in, res))
	}
	cases := []struct {
		name       string
		ev         *CloudEvent
		failed     bool
		background any // the line's background field: true, or nil when absent
		task       any
	}{
		{"asked for", workerEvent(backgroundBash(project, "tu-1", "b1", "gate")), false, true, "b1"},
		{"moved by the user", bash("tu-2", map[string]any{"command": "x"}, map[string]any{"backgroundTaskId": "b2"}), false, true, "b2"},
		{"no id in the response", bash("tu-3", map[string]any{"command": "x", "run_in_background": true}, map[string]any{}), false, true, nil},
		{"foreground output that quotes the harness", bash("tu-6", map[string]any{"command": "cat log"},
			map[string]any{"stdout": quotedStart, "output": quotedStart}), false, nil, nil},
		{"error flag", bash("tu-7", map[string]any{"command": "x", "run_in_background": true}, map[string]any{"is_error": true}), false, nil, nil},
		{"foreground", bash("tu-4", map[string]any{"command": "x"}, map[string]any{"stdout": "ok"}), false, nil, nil},
		{"failed", bash("tu-5", map[string]any{"command": "x", "run_in_background": true}, nil), true, nil, nil},
	}
	for i, c := range cases {
		recordDelegateToolEnd(c.ev, project, "sid-1", c.failed)
		l := eventsOf(t, runDir)[i]
		if l["kind"] != "tool_end" || l["background"] != c.background || l["task"] != c.task {
			t.Errorf("%s: %v, want background %v task %v", c.name, l, c.background, c.task)
		}
	}
}

// Codex and Antigravity end a shell call when the shell ends: never marked.
func TestDelegateShell_OtherHarnessesUnmarked(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	for i, h := range []Harness{HarnessCodex, HarnessAntigravity} {
		ev := workerEvent(backgroundBash(project, "tu-1", "b1", "gate"))
		ev.Harness = h
		recordDelegateToolEnd(ev, project, "sid-1", false)
		if l := eventsOf(t, runDir)[i]; l["background"] != nil || l["task"] != nil {
			t.Errorf("%s: %v", h, l)
		}
	}
}

// Claude sends no task-notification for a shell it stops with TaskStop, so
// that call's tool_end names the task it ended. A failed stop ends nothing.
func TestDelegateShell_TaskStopNamesTheTask(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	stop := func(tool, key string) *CloudEvent {
		return workerEvent(claudePost(project, tool, "tu-s", map[string]any{key: "b1"}, map[string]any{"message": "Successfully stopped task: b1"}))
	}
	recordDelegateToolEnd(stop("TaskStop", "task_id"), project, "sid-1", false)
	recordDelegateToolEnd(stop("KillShell", "shell_id"), project, "sid-1", false)
	recordDelegateToolEnd(stop("TaskStop", "task_id"), project, "sid-1", true)
	lines := eventsOf(t, runDir)
	if lines[0]["task"] != "b1" || lines[1]["task"] != "b1" || lines[2]["task"] != nil {
		t.Fatalf("%v", lines)
	}
	if lines[0]["background"] != nil {
		t.Fatalf("a stop is a real end: %v", lines[0])
	}
}

// The notification closes the shell, whatever its status, at both hooks that
// read the transcript, and only once.
func TestDelegateShell_NotificationWritesToolEnd(t *testing.T) {
	for status, summary := range map[string]string{
		"completed": `Background command "gate" completed (exit code 0)`,
		"failed":    `Background command "gate" failed with exit code 1`,
		"killed":    `Background command "gate" was stopped`,
		"stopped":   "Background shell command didn't finish before the previous session ended", // no kind is parsed from this one
	} {
		for name, hook := range map[string]func(*CloudEvent) (*HookResult, error){"stop": Stop, "prompt": UserPrompt} {
			t.Run(status+"/"+name, func(t *testing.T) {
				project, runDir, _ := delegateWorker(t)
				transcript := filepath.Join(t.TempDir(), "session.jsonl")
				appendFile(t, transcript, notificationLine("b1", "tu-1", "", status, summary))
				ev := &CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript,
					Prompt: "<task-notification>b1</task-notification>"}
				for range 2 {
					if _, err := hook(ev); err != nil {
						t.Fatal(err)
					}
				}
				lines := eventsOf(t, runDir)
				if got := kindsOf(lines, "tu-1"); len(got) != 1 || got[0] != "tool_end" {
					t.Fatalf("shell events %v in %v", got, lines)
				}
				// The turn event comes first. At a prompt, the other order would
				// show an ended turn with no shell: an idle worker.
				if got := kindsOf(lines, ""); got[0] != name || got[1] != "tool_end" {
					t.Fatalf("order %v, want %s then tool_end", got, name)
				}
			})
		}
	}
}

// One long turn can write more than one Stop pass reads. A notification past
// it would leave the shell open for good, so a worker's Stop reads on.
func TestDelegateShell_StopReadsAWholeLongTurn(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	defer func(p runPass) { runStopPass = p }(runStopPass)
	runStopPass = runPass{bytes: 1 << 10, ends: 1 << 20}
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	for range 100 {
		appendFile(t, transcript, `{"type":"user","message":{"content":"a line of the turn, about a hundred bytes long in all"}}`+"\n")
	}
	appendFile(t, transcript, notificationLine("b1", "tu-1", "", "completed", `Background command "gate" completed (exit code 0)`))
	if _, err := Stop(&CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript}); err != nil {
		t.Fatal(err)
	}
	if got := kindsOf(eventsOf(t, runDir), "tu-1"); len(got) != 1 {
		t.Fatalf("shell events %v, want its tool_end", got)
	}
}

// The end names its task too. After a restart Claude reports the shells it
// lost in one notification: several task ids and no tool_use_id.
func TestDelegateShell_NotificationNamesItsTasks(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	appendFile(t, transcript, notificationLine("b1", "tu-1", "", "completed", `Background command "gate" completed (exit code 0)`))
	appendFile(t, transcript, lostShellsLine)
	if _, err := Stop(&CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range eventsOf(t, runDir) {
		if l["kind"] == "tool_end" {
			id, _ := l["tool_use_id"].(string)
			got = append(got, id+"/"+l["task"].(string))
		}
	}
	if want := "tu-1/b1 /b2 /b3"; strings.Join(got, " ") != want {
		t.Fatalf("ends %q, want %q", strings.Join(got, " "), want)
	}
}

// A subagent that was stopped or failed may fire no SubagentStop. Its
// notification names the agent, which ends the shells it started.
func TestDelegateShell_AgentNotificationNamesTheAgent(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	appendFile(t, transcript, notificationLine("a1", "tu-1", "", "killed", `Agent "look" was stopped by Claude`))
	if _, err := Stop(&CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript}); err != nil {
		t.Fatal(err)
	}
	lines := eventsOf(t, runDir)
	if len(lines) != 2 || lines[1]["kind"] != "tool_end" || lines[1]["task"] != "a1" {
		t.Fatalf("%v, want a tool_end for a1", lines)
	}
}

// A monitor's notification is no shell's end.
func TestDelegateShell_MonitorWritesNoToolEnd(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	appendFile(t, transcript, notificationLine("m1", "tu-2", "", "completed", `Monitor "log" stream ended`))
	if _, err := Stop(&CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript}); err != nil {
		t.Fatal(err)
	}
	if got := kindsOf(eventsOf(t, runDir), ""); len(got) != 1 || got[0] != "stop" {
		t.Fatalf("events %v, want only the stop", got)
	}
}

// A pass ends at its last whole line, so it can cover much less than its
// size. Lines just over half a pass make each pass cover one line: the bound
// is on bytes, and 100 such passes are far from it.
func TestDelegateShell_StopBoundCountsBytesNotPasses(t *testing.T) {
	defer func(p runPass, b int64) { runStopPass, workerStopBytes = p, b }(runStopPass, workerStopBytes)
	if workerStopBytes != 268435456 {
		t.Errorf("bound %d, want 256MB", workerStopBytes)
	}
	runStopPass = runPass{bytes: 1 << 10, ends: 1 << 20}
	line := `{"type":"user","message":{"content":"` + strings.Repeat("x", 560) + `"}}` + "\n" // about 600 bytes
	for _, c := range []struct {
		name   string
		bound  int64
		offset string // saved by an earlier pass, or ""
		want   int
	}{
		{"inside the bound", workerStopBytes, "", 1},
		{"past the bound", 10 << 10, "", 0},
		{"a rewritten transcript, read from its start", workerStopBytes, "99999999", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			project, runDir, _ := delegateWorker(t)
			workerStopBytes = c.bound
			if c.offset != "" {
				dir := filepath.Join(project, ".wipnote", "sessions", "sid-1")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				appendFile(t, filepath.Join(dir, runOffsetFile), c.offset)
			}
			transcript := filepath.Join(t.TempDir(), "session.jsonl")
			appendFile(t, transcript, strings.Repeat(line, 100))
			appendFile(t, transcript, notificationLine("b1", "tu-1", "", "completed", `Background command "gate" completed (exit code 0)`))
			if _, err := Stop(&CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript}); err != nil {
				t.Fatal(err)
			}
			if got := kindsOf(eventsOf(t, runDir), "tu-1"); len(got) != c.want {
				t.Fatalf("shell events %v, want %d", got, c.want)
			}
		})
	}
}

// When the offset cannot be saved, every pass would read the same lines: the
// loop stops after one, and writes the end once.
func TestDelegateShell_StopEndsWhenAPassMakesNoProgress(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	if err := os.MkdirAll(filepath.Join(project, ".wipnote", "sessions", "sid-1", runOffsetFile), 0o755); err != nil {
		t.Fatal(err) // a folder where the offset file belongs
	}
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	appendFile(t, transcript, notificationLine("b1", "tu-1", "", "completed", `Background command "gate" completed (exit code 0)`))
	if _, err := Stop(&CloudEvent{SessionID: "sid-1", CWD: project, Harness: HarnessClaude, TranscriptPath: transcript}); err != nil {
		t.Fatal(err)
	}
	if got := kindsOf(eventsOf(t, runDir), "tu-1"); len(got) != 1 {
		t.Fatalf("shell events %v, want one tool_end", got)
	}
}

// Outside a delegate worker the notification writes no delegate event.
func TestDelegateShell_NoEventOutsideAWorker(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	t.Setenv(DelegateRunEnv, "")
	transcript := notifiedTranscript(t, "b1", "tu-1", "ok\n", `Background command "gate" completed (exit code 0)`)
	if n := SyncTranscriptRuns(project, "sid-1", transcript); n != 1 {
		t.Fatalf("%d ends, want 1", n)
	}
	if m, _ := filepath.Glob(filepath.Join(runDir, "events-*")); len(m) != 0 {
		t.Fatalf("events written: %v", m)
	}
}
