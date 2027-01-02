package cloud

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

func TestCloudTextLines(t *testing.T) {
	for _, bad := range []string{"feat-" + "deadbeef", "/Users/test/private", "token=hunter2hunter2"} {
		if err := CheckText("First\n" + bad); err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), bad) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
func TestCloudClaudeEnvironment(t *testing.T) {
	e := newEnv(t, `echo "$3 $4" >"$here/env"; created yes`)
	r := e.request()
	r.Environment = "env-one"
	if _, err := e.claude.Start(context.Background(), r); err != nil || e.read("env") != "--environment env-one" {
		t.Fatal(err, e.read("env"))
	}
}
func TestCloudCodex(t *testing.T) {
	fake := fakeCodexCloud(t)
	ctx := context.Background()
	e := newEnv(t, "")
	c := &Codex{Store: e.claude.Store}
	r := e.request()
	r.Environment = "env-a"
	fake("echo codex-cli 0.174.0")
	if _, err := c.Start(ctx, r); err == nil || !strings.Contains(err.Error(), "npm install -g @openai/codex@latest") {
		t.Fatal(err)
	}
	e.noRun()
	fake(`if [ "$1" = --version ]; then echo codex-cli 0.175.0; exit; fi
case "$*" in
 "exec --cloud --json --env env-a "*) answer=first;;
 "exec resume --cloud --json thread-1 again") answer=second;;
 *) exit 22;;
esac
echo '{"type":"thread.started","thread_id":"thread-1"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"'$answer'"}}'
echo '{"type":"turn.completed"}'`)
	if _, err := c.Start(ctx, r); err != nil {
		t.Fatal(err)
	}
	if s := awaitCodex(t, c, testRun); s.Body != "first" || s.SessionID != "thread-1" {
		t.Fatal(s)
	}
	if _, err := c.FollowUp(ctx, testRun, "again", cloudgate.Grant()); err != nil {
		t.Fatal(err)
	}
	if s := awaitCodex(t, c, testRun); s.Body != "second" {
		t.Fatal(s)
	}
	for i, end := range []string{"exit 1", "exit 0"} {
		fake(`if [ "$1" = --version ]; then echo codex-cli 0.175.0; exit; fi
echo '{"type":"thread.started","thread_id":"cut"}'
` + end)
		r.RunID = []string{"dlg-111111111111", "dlg-222222222222"}[i]
		if _, err := c.Start(ctx, r); err != nil {
			t.Fatal(err)
		}
		if s := awaitCodex(t, c, r.RunID); s.State != StateFailed {
			t.Fatal(s)
		}
	}
}
func TestCloudCollect(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	s := Session{Commit: runGit(t, r.project, "rev-parse", "HEAD"), SessionID: "session_abc", State: StateStarted}
	if _, err := Collect(ctx, r.project, testRun, s, true); err == nil {
		t.Fatal("accepted missing branch")
	}
	work := "delegate/" + testRun
	report := work + "-result"
	sha := r.branch(work)
	r.push(work)
	r.push(work + ":refs/heads/copied")
	runGit(t, r.project, "checkout", "main")
	runGit(t, r.project, "commit", "--allow-empty", "-m", "stray\n\nClaude-Session: session_abc")
	stray := runGit(t, r.project, "rev-parse", "HEAD")
	r.push("main")
	runGit(t, r.project, "checkout", "-b", report)
	writeTestFile(t, filepath.Join(r.project, "result.md"), "Done")
	r.commitAll()
	r.push(report)
	got, err := Collect(ctx, r.project, testRun, s, true)
	if err != nil || got.Body != "Done" || len(got.Commits) != 1 || got.Commits[0] != sha || !strings.Contains(strings.Join(got.Strays, " "), stray) {
		t.Fatalf("%+v %v", got, err)
	}
	if !strings.Contains(strings.Join(got.Strays, " "), "copied "+sha) {
		t.Fatal(got.Strays)
	}
	refs := runGit(t, r.project, "ls-remote", "--heads", "origin")
	if strings.Contains(refs, report) || !strings.Contains(refs, work) || !strings.Contains(refs, "main") {
		t.Fatal(refs)
	}
}

func TestCloudFollowupDropsOldReport(t *testing.T) {
	e := newEnv(t, "created abc123")
	e.mustStart(StateStarted)
	run, err := e.claude.Store.Run(testRun)
	if err != nil {
		t.Fatal(err)
	}
	_, err = update(run, func(s Session) (Session, error) { s.Body = "old"; return s, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.claude.FollowUp(context.Background(), testRun, "again", cloudgate.Grant()); err != nil {
		t.Fatal(err)
	}
	s, err := load(run)
	if err != nil || s.Body != "" {
		t.Fatal(s, err)
	}
}

func TestCloudMissingWorkerBranch(t *testing.T) {
	r := newTestRepo(t)
	s := Session{Commit: runGit(t, r.project, "rev-parse", "HEAD"), Body: "Reviewed"}
	got, err := Collect(context.Background(), r.project, testRun, s, false)
	if err != nil || got.Body != "Reviewed" || !got.Missing {
		t.Fatal(got, err)
	}
}

func awaitCodex(t *testing.T, c *Codex, id string) Session {
	t.Helper()
	for range 200 {
		s, err := c.Look(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if s.State == StateFailed || s.Body != "" {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no result")
	return Session{}
}

func fakeCodexCloud(t *testing.T) func(string) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return func(script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCloudStaleRemote(t *testing.T) {
	r := newTestRepo(t)
	s := Session{Commit: runGit(t, r.project, "rev-parse", "HEAD")}
	runGit(t, r.project, "update-ref", "refs/remotes/origin/delegate/"+testRun, s.Commit)
	got, err := Collect(context.Background(), r.project, testRun, s, false)
	if err != nil || !got.Missing {
		t.Fatal(got, err)
	}
}

func TestCloudDoesNotClaimExistingReport(t *testing.T) {
	e := newEnv(t, "created yes")
	e.push("main:refs/heads/delegate/" + testRun + "-result")
	r := e.request()
	r.Managed = true
	_, err := e.claude.Start(context.Background(), r)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
	e.noRun()
}

func TestCloudUnmarkedDefault(t *testing.T) {
	e := newEnv(t, "created abc")
	e.branch("develop")
	e.push("develop")
	r := e.request()
	r.Managed = true
	r.Branch = "develop"
	ctx := context.Background()
	s, err := e.claude.Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, e.project, "checkout", "main")
	first := e.commit("first")
	second := e.commit("second")
	e.push("main")
	got, err := Collect(ctx, e.project, testRun, s, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{first, second} {
		if !strings.Contains(strings.Join(got.Strays, " "), "main "+sha) {
			t.Fatal(got.Strays)
		}
	}
}
func TestCloudTurnReport(t *testing.T) {
	e := newEnv(t, "created abc")
	r := e.request()
	r.Managed = true
	ctx := context.Background()
	if _, err := e.claude.Start(ctx, r); err != nil {
		t.Fatal(err)
	}
	old := "delegate/" + testRun + "-result"
	writeTestFile(t, filepath.Join(e.project, "result.md"), "old")
	e.commitAll()
	e.push("main:refs/heads/" + old)
	if _, err := e.claude.FollowUp(ctx, testRun, "again", cloudgate.Grant()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Gather(ctx, e.claude.Store, testRun, true); err != ErrPending {
		t.Fatalf("accepted old report: %v", err)
	}
	if !strings.Contains(e.read("message"), old+"-2") {
		t.Fatal(e.read("message"))
	}
	writeTestFile(t, filepath.Join(e.project, "result.md"), "new")
	e.commitAll()
	e.push("main:refs/heads/" + old + "-2")
	if s, _, err := Gather(ctx, e.claude.Store, testRun, true); err != nil || s.Body != "new" {
		t.Fatal(s, err)
	}
}
