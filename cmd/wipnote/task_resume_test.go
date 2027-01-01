package main

import (
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/hooks"
)

func TestTaskSessionRestart(t *testing.T) {
	for _, mode := range []string{"exit", "clear", "crash"} {
		t.Run(mode, func(t *testing.T) {
			p, a := taskSessionFixture(t)
			t.Setenv(hooks.DelegateRunEnv, "")
			t.Setenv("WIPNOTE_SESSION_FAMILY_ID", "")
			b, err := p.Features.Create("second")
			must(t, err)
			for _, id := range []string{a, b.ID, a} {
				must(t, wiSetStatusWithAgent("feature", id, "in-progress", taskTestSession, ""))
			}
			task := createTestTask(t, "before exit")
			event := &hooks.CloudEvent{SessionID: taskTestSession, Reason: mode, Source: "resume"}
			before, err := hooks.SessionStart(event, projectDirFlag)
			must(t, err)
			result := restartTaskSession(t, event, task)
			got := taskTestOK(t, "", "list")
			if strings.Contains(got, task) != (mode != "clear") {
				t.Fatalf("list = %s", got)
			}
			if mode == "clear" {
				return
			}
			if result.AdditionalContext != before.AdditionalContext {
				t.Errorf("resume context changed from %q to %q", before.AdditionalContext, result.AdditionalContext)
			}
			who, _ := taskDiagnosticCLI(t, "who", "--json")
			if !strings.Contains(who, a) {
				t.Error(who)
			}
			createTestTask(t, "after restart")
			n, err := p.Features.Get(a)
			must(t, err)
			if len(n.Steps) != 2 {
				t.Fatal(n.Steps)
			}
			must(t, wiSetStatusWithAgent("feature", a, "done", taskTestSession, ""))
			who, _ = taskDiagnosticCLI(t, "who", "--json")
			if !strings.Contains(who, b.ID) {
				t.Error(who)
			}
		})
	}
}

func TestTaskBareResumeFamily(t *testing.T) {
	taskSessionFixture(t)
	t.Setenv("WIPNOTE_SESSION_FAMILY_ID", "")
	must(t, agent.RegisterSessionFamily(projectDirFlag, taskTestSession, "original"))
	task := createTestTask(t, "family work")
	_, err := hooks.SessionStart(&hooks.CloudEvent{SessionID: taskTestSession, Source: "resume"}, projectDirFlag)
	must(t, err)
	if got := taskTestOK(t, "", "list"); !strings.Contains(got, task) {
		t.Fatal(got)
	}
}

func restartTaskSession(t *testing.T, event *hooks.CloudEvent, task string) *hooks.HookResult {
	t.Helper()
	mode := event.Reason
	if mode != "crash" {
		_, err := hooks.SessionEnd(event, projectDirFlag)
		must(t, err)
		if strings.Contains(taskTestOK(t, "", "list"), task) {
			t.Fatal("end left claim open")
		}
	}
	if mode == "clear" {
		event.Source = "clear"
	}
	result, err := hooks.SessionStart(event, projectDirFlag)
	must(t, err)

	return result
}

func TestTaskLauncherResume(t *testing.T) {
	for name, kind := range map[string]hooks.Harness{"codex": hooks.HarnessCodex, "antigravity": hooks.HarnessAntigravity} {
		t.Run(name, func(t *testing.T) {
			p, id := noteFixture(t)
			t.Setenv(hooks.DelegateRunEnv, "")
			t.Setenv("WIPNOTE_SESSION_FAMILY_ID", "")
			t.Setenv("WIPNOTE_SESSION_ID", taskTestSession)
			t.Setenv("CODEX_THREAD_ID", taskTestSession)
			t.Setenv("WIPNOTE_AGENT_ID", name)
			t.Setenv("WIPNOTE_HARNESS", name)
			event := &hooks.CloudEvent{SessionID: taskTestSession, Harness: kind, Source: "startup"}
			_, err := hooks.SessionStart(event, projectDirFlag)
			must(t, err)
			must(t, wiSetStatusWithAgent("feature", id, "in-progress", taskTestSession, name))
			task := createTestTask(t, "before exit")
			event.Reason, event.Source = "exit", "resume"
			restartTaskSession(t, event, task)
			if got := taskTestOK(t, "", "list"); !strings.Contains(got, task) {
				t.Errorf("list = %s", got)
			}
			if who, _ := taskDiagnosticCLI(t, "who", "--json"); !strings.Contains(who, id) {
				t.Errorf("who = %s", who)
			}
			createTestTask(t, "after resume")
			n, err := p.Features.Get(id)
			must(t, err)
			if len(n.Steps) != 2 {
				t.Fatal(n.Steps)
			}
		})
	}
}
