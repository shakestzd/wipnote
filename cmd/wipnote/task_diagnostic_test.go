package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func taskDiagnosticCLI(t *testing.T, args ...string) (string, string) {
	t.Helper()
	dir := projectDirFlag
	defer func() { projectDirFlag = dir }()
	var err error
	out, diag := captureStreams(t, func() {
		old := stderr
		stderr = os.Stderr
		defer func() { stderr = old }()
		_, err = runCLI(t, append([]string{"--project-dir", dir}, args...)...)
	})
	if err != nil {
		t.Errorf("%v: %v", args, err)
	}
	return out, diag
}

func TestWhoTaskScopeWarning(t *testing.T) {
	for _, problem := range []string{"session index", "unreadable"} {
		t.Run(problem, func(t *testing.T) {
			p, id := noteFixture(t)
			recordClaimEpisodeOpen(nil, p.ProjectDir, "session-testing", "", id, time.Now())
			path := claimLedgerStore(p.ProjectDir).ShardPath("session-testing")
			if problem == "unreadable" {
				must(t, os.Rename(path, path+".saved"))
				must(t, os.Mkdir(path, 0755))
			}
			out, _ := taskDiagnosticCLI(t, "who", "--json")
			var result struct {
				Session string `json:"session_id"`
				Family  string `json:"session_family_id"`
				Warning string `json:"warning"`
			}
			if err := json.Unmarshal([]byte(out), &result); err != nil || result.Session != "session-testing" || result.Family != "session-testing" || !strings.Contains(result.Warning, "claim") || strings.Contains(result.Warning, "\n") {
				t.Errorf("who: %s %v", out, err)
			}
			text, _ := taskDiagnosticCLI(t, "who")
			if strings.Count(text, "Warning:") != 1 || !strings.Contains(text, result.Warning) || strings.Contains(text, "No active claim.") {
				t.Errorf("text: %s", text)
			}
			if _, err := taskTestRun(t, "", "list"); err == nil || !strings.Contains(err.Error(), "wipnote who") {
				t.Errorf("missing recovery advice: %v", err)
			}
		})
	}
}

func TestTaskStartOtherFamily(t *testing.T) {
	p, id := noteFixture(t)
	t.Setenv("WIPNOTE_TASK_SESSION_ID", "other")
	createTestTask(t, "unrelated")
	t.Setenv("WIPNOTE_TASK_SESSION_ID", "")
	recordClaimEpisodeOpen(nil, p.ProjectDir, "session-testing", "", id, time.Now())
	out, _ := taskDiagnosticCLI(t, "who", "--json")
	if !strings.Contains(out, `"warning"`) {
		t.Error(out)
	}
	for _, args := range [][]string{{"feature", "start", id}, {"feature", "create", "Next", "--standalone", "test", "--start"}} {
		out, diag := taskDiagnosticCLI(t, args...)
		if !strings.Contains(strings.ToLower(out), "started") || strings.Contains(diag, "session list") || strings.Contains(diag, "session index") {
			t.Error(out, diag)
		}
	}
	tasks, err := p.Tasks("other", "").List()
	if err != nil || len(tasks) != 1 || tasks[0].Subject != "unrelated" {
		t.Fatal(tasks, err)
	}
}

func taskStartArgs(command, id string) ([]string, string) {
	if command == "create" {
		return []string{"feature", "create", "Next", "--standalone", "test", "--start"}, "Next"
	}
	return []string{"feature", "start", id}, "Progress"
}

func TestTaskStartKeepsSessionTasks(t *testing.T) {
	for _, command := range []string{"start", "create"} {
		t.Run(command, func(t *testing.T) {
			p, id := noteFixture(t)
			t.Setenv("WIPNOTE_CACHE_DIR", t.TempDir())
			t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "none")
			task := createTestTask(t, "draft")
			args, title := taskStartArgs(command, id)
			wantCommits := 1
			if command == "create" {
				wantCommits = 2
			}
			out, diag := taskDiagnosticCLI(t, args...)
			if strings.Count(diag, "tasks stay in the session list") != 1 || !strings.Contains(diag, "claim") {
				t.Error(diag)
			}
			if !strings.Contains(strings.ToLower(out), "started") || strings.Count(diag, "artifact commit skipped") != wantCommits {
				t.Error(out, diag)
			}
			if got := ReadStatuslineCache(p.ProjectDir); !strings.Contains(got, title) {
				t.Errorf("cache %q", got)
			}
			tasks, err := p.Tasks("session-testing", "").List()
			if err != nil || len(tasks) != 1 || tasks[0].ID != task {
				t.Fatal(tasks, err)
			}
		})
	}
}
