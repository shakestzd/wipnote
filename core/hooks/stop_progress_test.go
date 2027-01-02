package hooks

import (
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/models"
)

func TestStopProgress(t *testing.T) {
	for _, tc := range []struct {
		name, tool, agent, status, note string
		ask                             bool
	}{
		{"asks once", "Edit", "", "in-progress", "", true},
		{"old note", "Write", "", "in-progress", "2026-01-01T00:00:00Z", true},
		{"current note", "Write", "", "in-progress", "2026-01-03T00:00:00Z", false},
		{"no changes", "Read", "", "in-progress", "", false},
		{"subagent", "Edit", "worker", "in-progress", "", false},
		{"completed", "Edit", "", "done", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, id := progressProject(t, tc.status, tc.note)
			recordTool(t, root, nudgeSession, tc.tool, "main.go", "")
			event := &CloudEvent{CWD: root, SessionID: nudgeSession, AgentID: tc.agent}
			for turn := 1; turn <= 2; turn++ {
				got, err := Stop(event)
				if err != nil {
					t.Fatal(err)
				}
				if tc.ask && turn == 1 {
					if got.Decision != "block" || !strings.Contains(got.Reason, "wipnote note "+id) {
						t.Fatalf("want progress reminder, got %+v", got)
					}
				} else if !got.Continue {
					t.Fatalf("turn %d: want allow, got %+v", turn, got)
				}
			}
		})
	}
}

func progressProject(t *testing.T, status, note string) (string, string) {
	t.Helper()
	for _, key := range []string{"WIPNOTE_PROJECT_DIR", "CLAUDE_PROJECT_DIR", "WIPNOTE_PARENT_SESSION", DelegateRunEnv, "CLAUDE_SESSION_ID"} {
		t.Setenv(key, "")
	}
	t.Setenv("WIPNOTE_SESSION_ID", nudgeSession)
	root := nudgeProject(t, true)
	t.Chdir(root)
	id := extractArticleID(nudgeItem)
	body := strings.Replace(nudgeItem, "in-progress", status, 1)
	if note != "" {
		props := html.EscapeString(`{"progress_notes":[{"time":"` + note + `","kind":"verified","text":"tested"}]}`)
		before, rest, _ := strings.Cut(body, `data-node-props="`)
		_, after, _ := strings.Cut(rest, `"`)
		body = before + `data-node-props="` + props + `"` + after
	}
	if err := os.WriteFile(filepath.Join(root, ".wipnote", "features", id+".html"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	CreateSessionHTML(root, &models.Session{SessionID: nudgeSession, CreatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)})
	return root, id
}

func TestStopProgressActive(t *testing.T) {
	root, _ := progressProject(t, "in-progress", "")
	recordTool(t, root, nudgeSession, "Edit", "main.go", "")
	event := &CloudEvent{CWD: root, SessionID: nudgeSession, StopHookActive: true}
	if got := stopProgressNudge(event, root, nudgeSession); got != nil {
		t.Fatalf("active stop returned %+v", got)
	}
	event.StopHookActive = false
	if got := stopProgressNudge(event, root, nudgeSession); got == nil || got.Decision != "block" {
		t.Fatalf("missing first reminder: %+v", got)
	}
}

// A nested harness can continue the worker's own session (claude -p --resume),
// so neither the session id nor the subagent checks tell the two apart. The
// reminder belongs to the worker, and the nested harness must not use it up.
func TestStopProgressSkipsNestedHarness(t *testing.T) {
	root, _ := progressProject(t, "in-progress", "")
	recordTool(t, root, nudgeSession, "Edit", "main.go", "")
	const run = "dlg-0123456789ab"
	if err := os.MkdirAll(filepath.Join(root, ".wipnote", "delegate", "runs", run), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(DelegateRunEnv, run)
	asked := func() bool {
		_, err := os.Stat(filepath.Join(root, ".wipnote", "sessions", nudgeSession, ".once-progress-note"))
		return err == nil
	}
	workerHook(t, root, nestCall{SID: nudgeSession, Kind: "session_start"})
	nestedHook(t, root, nestCall{SID: nudgeSession, Kind: "Stop"})
	if asked() {
		t.Error("the nested harness used up the worker's reminder")
	}
	workerHook(t, root, nestCall{SID: nudgeSession, Kind: "Stop"})
	if !asked() {
		t.Error("the worker got no reminder")
	}
}

func TestSmallSessionProgressWording(t *testing.T) {
	root, id := progressProject(t, "in-progress", "")
	recordTool(t, root, nudgeSession, "Edit", "main.go", "")
	e := &CloudEvent{CWD: root, SessionID: nudgeSession, Harness: HarnessClaude, TranscriptPath: transcriptAt(t, root, 20000, time.Now())}
	got, err := Stop(e)
	want := "Before stopping, record your progress with `wipnote note " + id + " --kind state \"what you verified, what failed, decisions and next action\"`."
	if err != nil || got.Decision != "block" || got.Reason != want {
		t.Fatalf("Stop returned %+v, %v", got, err)
	}
}
