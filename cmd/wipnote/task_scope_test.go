package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskRestartSelection(t *testing.T) {
	p, a := taskSessionFixture(t)
	b, err := p.Features.Create("B")
	must(t, err)
	for _, id := range []string{a, b.ID, a} {
		must(t, wiSetStatusWithAgent("feature", id, "in-progress", taskTestSession, ""))
	}
	createTestTask(t, "back")
	n, err := p.Features.Get(a)
	if err != nil || len(n.Steps) != 1 {
		t.Error("task missing on A", err)
	}
	out, _ := taskDiagnosticCLI(t, "who", "--json")
	var who whoOutput
	if err := json.Unmarshal([]byte(out), &who); err != nil || who.WorkItem != a {
		t.Error(out, err)
	}
	rows, err := claimLedgerStore(p.ProjectDir).ReadShard(taskTestSession)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	db, err := openDB(p.ProjectDir)
	must(t, err)
	defer db.Close()
	var got string
	if err := db.QueryRow("SELECT work_item_id FROM active_work_items WHERE session_id=?", taskTestSession).Scan(&got); err != nil || got != a {
		t.Error(got, err)
	}
}

func TestTaskMissingSession(t *testing.T) {
	taskSessionFixture(t)
	t.Chdir(t.TempDir())
	for _, key := range []string{"WIPNOTE_SESSION_ID", "CODEX_THREAD_ID", "CLAUDE_CODE_SESSION_ID", "GEMINI_SESSION_ID", "ANTIGRAVITY_SESSION_ID", "WIPNOTE_TASK_SESSION_ID"} {
		t.Setenv(key, "")
	}
	if _, err := taskTestRun(t, "", "list"); err == nil || !strings.Contains(err.Error(), "session") {
		t.Fatal(err)
	}
}

func TestTaskExplicitSession(t *testing.T) {
	taskSessionFixture(t)
	createTestTask(t, "mine")
	t.Setenv("WIPNOTE_HARNESS", "codex")
	t.Setenv("CODEX_THREAD_ID", "other")
	t.Setenv("WIPNOTE_SESSION_ID", "other")
	t.Setenv("WIPNOTE_TASK_SESSION_ID", taskTestSession)
	if out := taskTestOK(t, "", "list"); !strings.Contains(out, "mine") {
		t.Fatal(out)
	}
}

func TestTaskUnavailableClaim(t *testing.T) {
	for _, problem := range []string{"unindexed", "unreadable"} {
		t.Run(problem, func(t *testing.T) {
			fixture, sid := noteFixture, "session-testing"
			if problem == "unreadable" {
				fixture, sid = taskSessionFixture, taskTestSession
			}
			p, id := fixture(t)
			createTestTask(t, "draft")
			if problem == "unreadable" {
				must(t, os.MkdirAll(filepath.Join(claimLedgerStore(p.ProjectDir).Dir(), "holder-"+id+".json"), 0755))
			}
			must(t, wiSetStatusWithAgent("feature", id, "in-progress", sid, ""))
			n, err := p.Features.Get(id)
			if err != nil || len(n.Steps) != 0 {
				t.Fatal("moved without claim", err)
			}
			if _, err := taskTestRun(t, "", "list"); err == nil {
				t.Error("accepted unavailable claim")
			}
		})
	}
}

func TestTaskFailedClaimWrite(t *testing.T) {
	p, id := taskSessionFixture(t)
	createTestTask(t, "draft")
	store := claimLedgerStore(p.ProjectDir)
	must(t, os.MkdirAll(store.Dir(), 0755))
	must(t, os.Chmod(store.Dir(), 0555))
	defer os.Chmod(store.Dir(), 0755)
	must(t, wiSetStatusWithAgent("feature", id, "in-progress", taskTestSession, ""))
	if got := taskTestOK(t, "", "list"); !strings.Contains(got, "draft") {
		t.Error(got)
	}
}
