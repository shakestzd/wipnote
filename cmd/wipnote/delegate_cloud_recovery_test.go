package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// codexWorker is an open Codex worker whose record is what a killed command left.
func codexWorker(t *testing.T, record string) externalProject {
	t.Helper()
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	d, _, err := delegateSessionDeps(filepath.Join(root, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	row, err := d.Ledger.Open(delegationledger.Record{Mode: "cloud", Name: "remote", Harness: "codex", WorkItem: id})
	if err != nil {
		t.Fatal(err)
	}
	if record == "" {
		return p
	}
	run, err := d.Store.CreateRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	sha := extGit(t, p.code, "rev-parse", "HEAD")
	record = fmt.Sprintf(`{"branch":"main","commit":%q,"default_branch":"main","default_commit":%q,%s}`, sha, sha, record)
	if err := run.WriteFile("cloud.json", []byte(record)); err != nil {
		t.Fatal(err)
	}
	return p
}

// A command that was killed between the save and the send.
func TestCloudCodex_ACutSendIsRecoverable(t *testing.T) {
	codexWorker(t, `"state":"running","pending":"sending","report_turn":2,"session_id":"thread-1","url":"https://chatgpt.com/codex"`)
	captureWaitExit(t)
	if out := mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, `"running"`) {
		t.Errorf("the cut turn is listed as running: %s", out)
	}
	began := time.Now()
	if out := mustCLI(t, "delegate", "wait", "remote", "--timeout", "20s"); !strings.Contains(out, `"gone"`) || !strings.Contains(out, "delegate send") || time.Since(began) > 10*time.Second {
		t.Errorf("wait after %s = %s", time.Since(began), out)
	}
	if out := mustCLI(t, "delegate", "stop", "remote"); strings.Contains(out, "process by hand") {
		t.Errorf("stop names a process that never existed: %s", out)
	}
	if out := mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, "remote") {
		t.Errorf("the slot is still held: %s", out)
	}
}

// A start that was killed before it had a run folder.
func TestCloudCodex_ACutStartReleasesItsSlot(t *testing.T) {
	codexWorker(t, "")
	if out := mustCLI(t, "delegate", "stop", "remote"); strings.Contains(out, "process by hand") {
		t.Errorf("stop names a process that never existed: %s", out)
	}
	if out := mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, "remote") {
		t.Errorf("the slot is still held: %s", out)
	}
}

// flakyCodex is a codex whose turns fail while the file fail exists, and go on
// for as long as the file busy does.
func flakyCodex(t *testing.T) (p externalProject, item string) {
	t.Helper()
	p, root, item := cloudFixture(t)
	proveFixture(t, root)
	p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
cat >/dev/null # the turn's own input must be empty
echo '{"type":"thread.started","thread_id":"thread-1"}'
while [ -e "`+p.base+`/busy" ]; do sleep 0.05; done
[ ! -e "`+p.base+`/fail" ] || exit 1
echo '{"type":"item.completed","item":{"type":"agent_message","text":"turn done"}}'
echo '{"type":"turn.completed"}'`)
	return p, item
}

func TestCloudCodex_AFailedTurnCanBeSentAgain(t *testing.T) {
	p, id := flakyCodex(t)
	captureWaitExit(t)
	p.write(t, "../../fail", "")
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	if out := mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s"); !strings.Contains(out, `"gone"`) {
		t.Fatalf("the failed turn = %s", out)
	}
	if err := os.Remove(filepath.Join(p.base, "fail")); err != nil {
		t.Fatal(err)
	}
	if out := mustCLI(t, "delegate", "send", "remote", "again"); !strings.Contains(out, `"turn":2`) && !strings.Contains(out, `"turn": 2`) {
		t.Errorf("the second send has no number of its own: %s", out)
	}
	if out := mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s"); !strings.Contains(out, "turn done") {
		t.Fatalf("the turn after a failure = %s", out)
	}
}

func TestCloudCodex_ABusyWorkerSaysSo(t *testing.T) {
	p, id := flakyCodex(t)
	p.write(t, "../../busy", "")
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	_, err := runCLI(t, "delegate", "send", "remote", "again")
	if err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("send to a busy worker = %v", err)
	}
	mustCLI(t, "delegate", "stop", "remote")
}

// A Claude send that nobody saw end, long ago.
func (r cloudReader) staleSend(t *testing.T) {
	t.Helper()
	d, _, err := delegateSessionDeps(filepath.Join(r.root, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := d.Store.Run(r.run)
	if err != nil {
		t.Fatal(err)
	}
	record := fmt.Sprintf(`{"report_turn":2,"pending":"sending","sent":1000000000,"default_branch":"main","default_commit":%q,"state":"started","session_id":"session_x","url":"https://claude.ai/code/session_x","branch":"main","commit":%q}`, r.commit, r.commit)
	if err := run.WriteFile("cloud.json", []byte(record)); err != nil {
		t.Fatal(err)
	}
}

func TestCloudClaude_AStaleSendIsSettled(t *testing.T) {
	r := newCloudReader(t)
	r.staleSend(t)
	code := captureWaitExit(t)
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, `"unknown"`) {
		t.Errorf("list = %s", out)
	}
	began := time.Now()
	if out := mustCLI(t, "delegate", "wait", "reader", "--timeout", "20s"); !strings.Contains(out, `"unknown"`) || time.Since(began) > 10*time.Second {
		t.Errorf("wait after %s = %s", time.Since(began), out)
	}
	if *code != 6 {
		t.Errorf("wait exits %d, want 6", *code)
	}
	if out, err := cloudResult(t, "reader"); err != nil || out.Result != "unknown" || !strings.Contains(out.Detail, "send") {
		t.Errorf("result = %+v, %v", out, err)
	}
	r.report(t, 2, "TURN TWO") // it had arrived after all
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, `"done"`) {
		t.Errorf("list with the report there = %s", out)
	}
	if out, err := cloudResult(t, "reader"); err != nil || out.Body != "TURN TWO" {
		t.Errorf("result = %+v, %v", out, err)
	}
}

// slowGit makes one git command sleep before it runs.
func (p externalProject) slowGit(t *testing.T, command string, seconds int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	p.script(t, "git", fmt.Sprintf(`case " $* " in *" %s "*) [ -e %q ] && { : >%q; sleep %d; } ;; esac
exec %q "$@"`, command, filepath.Join(p.base, "slow"), filepath.Join(p.base, "reached"), seconds, real))
}

func (p externalProject) await(t *testing.T, name string) {
	t.Helper()
	for range 500 {
		if _, err := os.Stat(filepath.Join(p.base, name)); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %s after 10 seconds", name)
}

// Ctrl-C and then a second signal end a review that collects.
func TestCloudReview_ASecondSignalStopsTheCollection(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	p.slowGit(t, "fetch", 30)
	p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
echo '{"type":"thread.started","thread_id":"thread-1"}'
: >"`+p.base+`/slow"
exec sleep 60`)
	done := make(chan error, 1)
	began := time.Now()
	go func() {
		_, err := runCLI(t, "delegate", "run", "--work-item", id, "--", "codex", "exec", "--cloud", "Review")
		done <- err
	}()
	p.await(t, "slow")
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	p.await(t, "reached")
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	err := <-done
	if err == nil || !strings.Contains(err.Error(), "may still run") || time.Since(began) > 20*time.Second {
		t.Errorf("after two signals and %s: %v", time.Since(began), err)
	}
	if out := mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, "cloud-") {
		t.Errorf("the review kept its slot: %s", out)
	}
}

// TestCloudReviewProcess is the command that the next test kills.
func TestCloudReviewProcess(t *testing.T) {
	item := os.Getenv("CLOUD_REVIEW_ITEM")
	if item == "" { // it is not that child, so it has nothing to do
		return
	}
	t.Setenv("HOME", os.Getenv("CLOUD_REVIEW_HOME")) // TestMain set another one
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	_, _ = runCLI(t, "delegate", "run", "--work-item", item, "--", "codex", "exec", "--cloud", "Review")
}

func TestCloudReview_AKilledOneReleasesItsSlot(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
echo '{"type":"thread.started","thread_id":"thread-1"}'
echo $$ >"`+p.base+`/pid.new"; mv "`+p.base+`/pid.new" "`+p.base+`/pid"
exec sleep 60`)
	child := exec.Command(os.Args[0], "-test.run", "^TestCloudReviewProcess$")
	child.Env = append(os.Environ(), "CLOUD_REVIEW_ITEM="+id, "CLOUD_REVIEW_HOME="+os.Getenv("HOME"))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	p.await(t, "pid")
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, "cloud-") || !strings.Contains(out, `"running"`) {
		t.Errorf("a review that runs is not listed: %s", out)
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	mustCLI(t, "delegate", "list", "--json") // it finds the killed one and closes it
	if out := mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, "cloud-") {
		t.Errorf("the killed review kept its slot: %s", out)
	}
	pid := 0
	_, _ = fmt.Sscan(readText(t, filepath.Join(p.base, "pid")), &pid)
	if state := processState(pid); state != "" && state != "Z" {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the local Codex process %d still runs (%s)", pid, state)
	}
}

// A worker can push its report branch and forget the file.
func TestCloudResult_AReportBranchWithoutAReport(t *testing.T) {
	r := newCloudReader(t)
	extGit(t, r.p.code, "checkout", "-q", "--detach", r.commit)
	extGit(t, r.p.code, "commit", "-q", "--allow-empty", "-m", "All checks pass")
	extGit(t, r.p.code, "push", "-q", "origin", "HEAD:refs/heads/"+r.branch(1))
	extGit(t, r.p.code, "checkout", "-q", "main")
	out, err := cloudResult(t, "reader")
	if err != nil || out.Result != "done" || !strings.Contains(out.Body, "result.md") || !strings.Contains(out.Body, "All checks pass") {
		t.Errorf("result = %+v, %v", out, err)
	}
	if r.remains(t, 1) {
		t.Error("the report branch is still public")
	}
}

func TestCloudResult_NamesAStrayOnce(t *testing.T) {
	r := newCloudReader(t)
	push := func(text string) string {
		extGit(t, r.p.code, "commit", "-q", "--allow-empty", "-m", text)
		extGit(t, r.p.code, "push", "-q", "origin", "main")
		return extGit(t, r.p.code, "rev-parse", "HEAD")
	}
	first := push("a normal merge")
	if out, err := cloudResult(t, "reader"); err != nil || !strings.Contains(strings.Join(out.Strays, " "), first) {
		t.Fatalf("result = %+v, %v", out, err)
	}
	second := push("another one")
	out, err := cloudResult(t, "reader")
	if strays := strings.Join(out.Strays, " "); err != nil || strings.Contains(strays, first) || !strings.Contains(strays, second) {
		t.Errorf("the second result = %+v, %v", out, err)
	}
}
