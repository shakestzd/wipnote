package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/workitem"
)

func TestTaskContinuation(t *testing.T) {
	p, id := taskSessionFixture(t)
	for _, sid := range []string{"first", taskTestSession} {
		must(t, agent.RegisterSessionFamily(projectDirFlag, sid, "shared"))
	}
	out, _ := taskDiagnosticCLI(t, "who", "--json")
	if !strings.Contains(out, `"shared"`) {
		t.Error(out)
	}
	t.Setenv("WIPNOTE_TASK_SESSION_ID", "first")
	task := createTestTask(t, "draft")
	t.Setenv("WIPNOTE_TASK_SESSION_ID", "")
	if out := taskTestOK(t, "", "list"); !strings.Contains(out, task) {
		t.Error(out)
	}
	must(t, wiSetStatusWithAgent("feature", id, "in-progress", taskTestSession, ""))
	n, err := p.Features.Get(id)
	if err != nil || len(n.Steps) != 1 || n.Steps[0].StepID != task {
		t.Fatal("missing shared step", err)
	}
}

func TestTaskFamilyError(t *testing.T) {
	p, _ := taskSessionFixture(t)
	must(t, os.Mkdir(filepath.Join(p.ProjectDir, "session-families.json"), 0755))
	if _, err := taskTestRun(t, "", "list"); err == nil || !strings.Contains(err.Error(), "family") {
		t.Fatal(err)
	}
}

func shellWithActiveSession(t *testing.T, sid string) {
	t.Helper()
	t.Chdir(projectDirFlag)
	hooks.WriteActiveSessionForHarness(sid, projectDirFlag, "")
	for _, key := range strings.Fields("WIPNOTE_SESSION_ID WIPNOTE_TASK_SESSION_ID CODEX_THREAD_ID CODEX_SESSION_ID CLAUDE_SESSION_ID CLAUDE_CODE_SESSION_ID GEMINI_SESSION_ID ANTIGRAVITY_SESSION_ID ANTIGRAVITY_CONVERSATION_ID") {
		t.Setenv(key, "")
	}
}

func TestTaskStartupIdentity(t *testing.T) {
	taskSessionFixture(t)
	shellWithActiveSession(t, "other")
	if _, err := runCLI(t, "--project-dir", projectDirFlag, "task", "list"); err == nil || !strings.Contains(err.Error(), "no task session") {
		t.Error(err)
	}
	if got := os.Getenv("WIPNOTE_SESSION_ID"); got != "" {
		t.Error(got)
	}
}

func TestTaskExactSelection(t *testing.T) {
	for _, kind := range []string{"track", "deleted"} {
		t.Run(kind, func(t *testing.T) {
			p, a := taskSessionFixture(t)
			recordClaimEpisodeOpen(nil, p.ProjectDir, taskTestSession, "", a, time.Now())
			if kind == "deleted" {
				b, err := p.Features.Create("B")
				must(t, err)
				recordClaimEpisodeOpen(nil, p.ProjectDir, taskTestSession, "", b.ID, time.Now())
				must(t, p.Features.Delete(b.ID))
				if _, err := taskTestRun(t, "", "list"); err == nil || !strings.Contains(err.Error(), b.ID) {
					t.Fatal(err)
				}
				return
			}
			tr, err := p.Tracks.Create("T")
			must(t, err)
			must(t, wiSetStatusWithAgent("track", tr.ID, "in-progress", taskTestSession, ""))
			createTestTask(t, "track step")
			n, err := p.Tracks.Get(tr.ID)
			if err != nil || len(n.Steps) != 1 {
				t.Error("missing track step", err)
			}
			out, _ := taskDiagnosticCLI(t, "who", "--json")
			if !strings.Contains(out, tr.ID) {
				t.Error(out)
			}
		})
	}
}

func TestTaskLateCreate(t *testing.T) {
	p, a := taskSessionFixture(t)
	stale, err := taskScope()
	must(t, err)
	b, err := p.Features.Create("B")
	must(t, err)
	must(t, wiSetStatusWithAgent("feature", a, "in-progress", taskTestSession, ""))
	subject := "late"
	if _, err := stale.Create(workitem.TaskInput{Subject: &subject}); err != nil {
		t.Fatal(err)
	}
	must(t, wiSetStatusWithAgent("feature", b.ID, "in-progress", taskTestSession, ""))
	n, err := p.Features.Get(a)
	if err != nil || len(n.Steps) != 1 {
		t.Fatal("missing late step", err)
	}
}

func TestTaskMoveWarning(t *testing.T) {
	for _, cmd := range []string{"start", "create"} {
		t.Run(cmd, func(t *testing.T) {
			p, id := taskSessionFixture(t)
			t.Setenv("WIPNOTE_CACHE_DIR", t.TempDir())
			t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "none")
			must(t, os.WriteFile(filepath.Join(p.ProjectDir, "tasks"), nil, 0600))
			args, title := taskStartArgs(cmd, id)
			out, diag := taskDiagnosticCLI(t, args...)
			if !strings.Contains(diag, "still waiting") || !strings.Contains(strings.ToLower(out), "started") || !strings.Contains(ReadStatuslineCache(p.ProjectDir), title) {
				t.Error(out, diag)
			}
		})
	}
}

func TestTaskNoStore(t *testing.T) {
	p := newExternalProject(t)
	t.Setenv("WIPNOTE_TASK_SESSION_ID", "caller")
	out, err := runCLI(t, "task", "list", "--json")
	if err != nil || !strings.Contains(out, `"noProject":true`) {
		t.Error(out, err)
	}
	p.assertNoStoreMade(t)
}

func TestTaskStartupMatchesCaller(t *testing.T) {
	t.Setenv("WIPNOTE_HARNESS", "codex")
	t.Setenv("WIPNOTE_SESSION_ID", "stale")
	t.Setenv("CODEX_THREAD_ID", "live")
	if got := agent.ResolveSessionID(t.TempDir()); got != "live" {
		t.Error(got)
	}
}

func TestTaskStartupForeignHarness(t *testing.T) {
	taskSessionFixture(t)
	for _, key := range strings.Fields("WIPNOTE_SESSION_ID CODEX_THREAD_ID CODEX_SESSION_ID CLAUDE_CODE_SESSION_ID CLAUDE_SESSION_ID") {
		t.Setenv(key, "")
	}
	t.Setenv("WIPNOTE_HARNESS", "codex")
	hooks.WriteActiveSessionForHarness("other", projectDirFlag, "claude")
	if got := agent.ResolveSessionID(projectDirFlag); got == "other" {
		t.Fatal(got)
	}
}

func TestTaskAgentScope(t *testing.T) {
	p, a := taskSessionFixture(t)
	b, err := p.Features.Create("B")
	must(t, err)
	recordClaimEpisodeOpen(nil, p.ProjectDir, taskTestSession, "", a, time.Now())
	recordClaimEpisodeOpen(nil, p.ProjectDir, taskTestSession, "child", b.ID, time.Now())
	for caller, want := range map[string]string{"": a, "child": b.ID, "other": a} {
		t.Setenv("WIPNOTE_AGENT_ID", caller)
		out, _ := taskDiagnosticCLI(t, "who", "--json")
		if !strings.Contains(out, want) {
			t.Error(caller, out)
		}
		createTestTask(t, caller+" step")
	}
	for id, count := range map[string]int{a: 2, b.ID: 1} {
		n, err := p.Features.Get(id)
		must(t, err)
		if len(n.Steps) != count {
			t.Error(id, err, len(n.Steps))
		}
	}
}

func TestTaskShellStart(t *testing.T) {
	for _, op := range []string{"start", "create"} {
		t.Run(op, func(t *testing.T) {
			p, id := taskSessionFixture(t)
			createTestTask(t, "private")
			shellWithActiveSession(t, taskTestSession)
			args, _ := taskStartArgs(op, id)
			out, _ := taskDiagnosticCLI(t, args...)
			tasks, err := p.Tasks(taskTestSession, "").List()
			if err != nil || len(tasks) != 1 || !strings.Contains(strings.ToLower(out), "started") {
				t.Error(tasks, err, out)
			}
		})
	}
}

func TestTaskResume(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIPNOTE_SESSION_FAMILY_ID", "")
	for _, id := range []string{"a", "b"} {
		must(t, agent.RegisterSessionFamily(dir, id, id+"-family"))
	}
	for _, id := range []string{"a", "unknown"} {
		path := filepath.Join(dir, ".wipnote", "sessions", id, "state.json")
		must(t, os.MkdirAll(filepath.Dir(path), 0755))
		must(t, os.WriteFile(path, []byte("{"), 0600))
	}
	if got := agent.SessionFamilyFor(dir, "a"); got != "a-family" {
		t.Error(got)
	}
	if got := resolveSessionFamilyID(dir, "fresh", "unknown", true); got != "fresh" {
		t.Error(got)
	}
}

func TestTaskClaimWarning(t *testing.T) {
	p, id := taskSessionFixture(t)
	t.Setenv("WIPNOTE_DEBUG", "")
	recordClaimEpisodeOpen(nil, p.ProjectDir, taskTestSession, "", id, time.Now())
	path := claimLedgerStore(p.ProjectDir).ShardPath(taskTestSession)
	must(t, os.Chmod(path, 0444))
	defer os.Chmod(path, 0644)
	_, diag := captureStreams(t, func() { recordClaimEpisodeOpen(nil, p.ProjectDir, taskTestSession, "", "next", time.Now()) })
	if !strings.Contains(diag, "Current item: next") || !strings.Contains(diag, "Warning:") {
		t.Error(diag)
	}
}

func TestTaskCreateReport(t *testing.T) {
	_, dir := prepProject(t)
	log := installLabelFake(t, labelOKScript)
	inHerdrPane(t, "w1:p4")
	t.Setenv("WIPNOTE_AGENT_ID", "")
	t.Setenv("WIPNOTE_DELEGATE_RUN", "")
	sid := os.Getenv("WIPNOTE_SESSION_ID")
	t.Setenv("CODEX_THREAD_ID", sid)
	out, _ := taskDiagnosticCLI(t, "feature", "create", "Next", "--standalone", "test", "--start")
	data, err := os.ReadFile(filepath.Join(dir, "sessions", sid, ".pending-session-title"))
	if calls := herdrCalls(t, log); len(calls) != 1 || calls[0] != "pane rename w1:p4 Next · "+strings.TrimSpace(string(data)) {
		t.Error(calls)
	}
	if err != nil || !strings.Contains(out, "Lane: ") || !strings.Contains(out, "Worktree: ") || !strings.Contains(out, strings.TrimSpace(string(data))) {
		t.Error(out, err)
	}
}

func TestTaskCreatorAndTrim(t *testing.T) {
	p, _ := taskSessionFixture(t)
	t.Setenv("WIPNOTE_AGENT_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("WIPNOTE_HARNESS", "")
	out := taskTestOK(t, `{"subject":"  draft  "}`, "create")
	for _, v := range []string{out, taskTestOK(t, "", "list")} {
		if !strings.Contains(v, `"subject":"draft"`) {
			t.Error(v)
		}
	}
	files, err := filepath.Glob(filepath.Join(p.ProjectDir, "tasks", "*.html"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(data), "codex") {
		t.Error("missing codex", err)
	}
}
