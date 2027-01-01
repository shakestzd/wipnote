package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/workitem"
)

func taskTestRun(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	dir := projectDirFlag
	root := buildRoot()
	projectDirFlag = dir
	root.PersistentPreRunE = nil
	root.PersistentPostRunE = nil
	var b bytes.Buffer
	root.SetOut(&b)
	root.SetErr(&b)
	root.SetIn(strings.NewReader(input))
	if input != "" {
		args = append(args, "--stdin-json")
	}
	root.SetArgs(append(append([]string{"task"}, args...), "--json"))
	err := root.Execute()
	return b.String(), err
}
func taskTestOK(t *testing.T, input string, args ...string) string {
	t.Helper()
	out, err := taskTestRun(t, input, args...)
	if err != nil {
		t.Fatal(err, out)
	}
	var b bytes.Buffer
	if err := json.Compact(&b, []byte(out)); err != nil {
		t.Fatal(err, out)
	}
	return b.String()
}
func createTestTask(t *testing.T, subject string) string {
	t.Helper()
	out := taskTestOK(t, fmt.Sprintf(`{"subject":%q,"description":"a\n\"b\"","activeForm":"Reading"}`, subject), "create")
	var result struct{ Task struct{ ID string } }
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Task.ID == "" {
		t.Fatal(out, err)
	}
	return result.Task.ID
}
func TestTaskCLIUpdate(t *testing.T) {
	noteFixture(t)
	a, b := createTestTask(t, "one"), createTestTask(t, "two")
	update := fmt.Sprintf(`{"taskId":%q,"subject":"changed","owner":"Jo","status":"in_progress","addBlockedBy":[%q]}`, b, a)
	out := taskTestOK(t, update, "update")
	if !strings.Contains(out, `"from":"pending","to":"in_progress"`) {
		t.Fatal(out)
	}
	out = taskTestOK(t, "", "get", b)
	for _, want := range []string{`"subject":"changed"`, `"description":"a\n\"b\""`, `"blockedBy":["` + a + `"]`} {
		if !strings.Contains(out, want) {
			t.Fatal(out)
		}
	}
	if out := taskTestOK(t, "", "get", a); !strings.Contains(out, `"blocks":["`+b+`"]`) {
		t.Fatal(out)
	}
	if out := taskTestOK(t, "", "list"); !strings.Contains(out, `"owner":"Jo"`) {
		t.Fatal(out)
	}
	taskTestOK(t, fmt.Sprintf(`{"taskId":%q,"status":"deleted"}`, a), "update")
	if out := taskTestOK(t, "", "get", a); !strings.Contains(out, `"task":null`) {
		t.Fatal(out)
	}
	if out := taskTestOK(t, "", "get", b); !strings.Contains(out, `"blockedBy":[]`) {
		t.Fatal(out)
	}
	if out := taskTestOK(t, update, "update"); !strings.Contains(out, `"success":false`) || !strings.Contains(out, `"error"`) {
		t.Fatal(out)
	}
}
func TestTaskCLICredential(t *testing.T) {
	noteFixture(t)
	for _, field := range []string{"description", "subject", "owner", "activeForm"} {
		_, err := taskTestRun(t, fmt.Sprintf(`{%q:"token=example-secret"}`, field), "create")
		if err == nil || !strings.Contains(err.Error(), "credential") || strings.Contains(err.Error(), "example-secret") {
			t.Fatal(err)
		}
	}
}
func TestTaskCLIStart(t *testing.T) {
	p, id := taskSessionFixture(t)
	a, b := createTestTask(t, "open"), createTestTask(t, "done")
	taskTestOK(t, fmt.Sprintf(`{"taskId":%q,"status":"completed"}`, b), "update")
	must(t, wiSetStatusWithAgent("feature", id, "in-progress", taskTestSession, ""))
	n, err := p.Features.Get(id)
	if err != nil || len(n.Steps) != 1 || n.Steps[0].StepID != a {
		t.Fatal(n, err)
	}
	if out := taskTestOK(t, "", "list"); !strings.Contains(out, a) || strings.Contains(out, b) {
		t.Fatal(out)
	}
}

func TestTaskCLICreateStart(t *testing.T) {
	p, id := taskSessionFixture(t)
	a := createTestTask(t, "open")
	n, err := p.Features.Get(id)
	must(t, err)
	must(t, finishWiCreate(p, p.ProjectDir, "feature", n, &wiCreateOpts{start: true}))
	n, err = p.Features.Get(id)
	if err != nil || len(n.Steps) != 1 || n.Steps[0].StepID != a {
		t.Fatal("missing moved step", err)
	}
	if out := taskTestOK(t, "", "list"); !strings.Contains(out, a) {
		t.Fatal(out)
	}
}

const taskTestSession = "bb003333-bbbb-cccc-dddd-eeee00006666"

func taskSessionFixture(t *testing.T) (*workitem.Project, string) {
	t.Helper()
	p, id := noteFixture(t)
	for _, key := range []string{"CODEX_THREAD_ID", "WIPNOTE_SESSION_ID", "CLAUDE_CODE_SESSION_ID"} {
		t.Setenv(key, taskTestSession)
	}
	seedSessionLedgerEntry(t, p.ProjectDir, taskTestSession)
	return p, id
}
