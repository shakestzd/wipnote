package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// cloudReader is an open Claude worker whose first turn waits for its report.
type cloudReader struct {
	p      externalProject
	root   string
	run    string
	commit string
}

func (p externalProject) script(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(p.base, name), []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func newCloudReader(t *testing.T) cloudReader {
	t.Helper()
	p, root, id := cloudFixture(t)
	path := proveFixture(t, root)
	proof := fmt.Sprintf(`{"hash":"%x","passed":true}`, sha256.Sum256([]byte(readText(t, path))))
	if err := os.WriteFile(filepath.Join(root, ".wipnote", "cloud-proof-claude.json"), []byte(proof), 0o600); err != nil {
		t.Fatal(err)
	}
	p.claudeAnswers(t, `printf 'Sent to cloud session.\nSession ID: %s\n' "$4"`)
	d, _, err := delegateSessionDeps(filepath.Join(root, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	row, err := d.Ledger.Open(delegationledger.Record{Mode: "cloud", Name: "reader", Harness: "claude", WorkItem: id})
	if err != nil {
		t.Fatal(err)
	}
	run, err := d.Store.CreateRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := cloudReader{p: p, root: root, run: row.ID, commit: extGit(t, p.code, "rev-parse", "HEAD")}
	record := fmt.Sprintf(`{"report_turn":1,"default_branch":"main","default_commit":%q,"state":"started","session_id":"session_x","url":"https://claude.ai/code/session_x","branch":"main","commit":%q}`, r.commit, r.commit)
	if err := run.WriteFile("cloud.json", []byte(record)); err != nil {
		t.Fatal(err)
	}
	return r
}

func (p externalProject) claudeAnswers(t *testing.T, reply string) {
	p.script(t, "claude", `if [ "$1" = --version ]; then echo "2.1.358 (Claude Code)"; exit; fi
printf '%s' "$2" >"`+p.base+`/message"
`+reply)
}

func (r cloudReader) branch(turn int) string {
	name := "delegate/" + r.run + "-result"
	if turn > 1 {
		name += "-" + strconv.Itoa(turn)
	}
	return name
}

// report publishes one turn's report, as the worker does.
func (r cloudReader) report(t *testing.T, turn int, text string) {
	t.Helper()
	extGit(t, r.p.code, "checkout", "-q", "--detach", r.commit)
	r.p.write(t, "result.md", text)
	extGit(t, r.p.code, "add", "result.md")
	extGit(t, r.p.code, "commit", "-qm", "report")
	extGit(t, r.p.code, "push", "-q", "origin", "HEAD:refs/heads/"+r.branch(turn))
	extGit(t, r.p.code, "checkout", "-q", "main")
}

func (r cloudReader) remains(t *testing.T, turn int) bool {
	t.Helper()
	return extGit(t, r.p.code, "ls-remote", "origin", "refs/heads/"+r.branch(turn)) != ""
}

type cloudOut struct {
	Result, Body, Detail string
	Turn                 int
	Commits, Strays      []string
	Reports              []struct {
		Turn int
		Body string
	}
}

// result runs delegate result, and reads the JSON also when it fails.
func cloudResult(t *testing.T, name string) (cloudOut, error) {
	t.Helper()
	text, err := runCLI(t, "delegate", "result", name)
	var out cloudOut
	if jsonErr := json.NewDecoder(strings.NewReader(text)).Decode(&out); jsonErr != nil {
		t.Fatalf("result printed no JSON: %v, %v\n%s", jsonErr, err, text)
	}
	return out, err
}

func TestCloudResult_KeepsTheWorkerOpenBetweenTurns(t *testing.T) {
	r := newCloudReader(t)
	r.report(t, 1, "TURN ONE")
	if out, err := cloudResult(t, "reader"); err != nil || out.Body != "TURN ONE" {
		t.Fatalf("first result = %+v, %v", out, err)
	}
	if r.remains(t, 1) {
		t.Error("the first report is still public")
	}
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, "reader") {
		t.Fatalf("result closed the worker: %s", out)
	}
	mustCLI(t, "delegate", "send", "reader", "again")
	if out, err := cloudResult(t, "reader"); err != nil || out.Result != "none" || out.Body != "" {
		t.Fatalf("result before the second report = %+v, %v", out, err)
	}
	r.report(t, 2, "TURN TWO")
	if out, err := cloudResult(t, "reader"); err != nil || out.Body != "TURN TWO" || out.Turn != 2 {
		t.Fatalf("second result = %+v, %v", out, err)
	}
	mustCLI(t, "delegate", "stop", "reader")
	if _, err := runCLI(t, "delegate", "send", "reader", "again"); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("send after stop = %v", err)
	}
}

func TestCloudResult_CollectsUnreadTurns(t *testing.T) {
	r := newCloudReader(t)
	r.report(t, 1, "TURN ONE")
	mustCLI(t, "delegate", "send", "reader", "again")
	r.report(t, 2, "TURN TWO")
	out, err := cloudResult(t, "reader")
	if err != nil || out.Body != "TURN TWO" || len(out.Reports) != 2 || out.Reports[0].Body != "TURN ONE" {
		t.Fatalf("result = %+v, %v", out, err)
	}
	if r.remains(t, 1) || r.remains(t, 2) {
		t.Error("a collected report is still public")
	}
}

func TestCloudSend_AnUnknownOutcomeIsAState(t *testing.T) {
	r := newCloudReader(t)
	r.report(t, 1, "TURN ONE")
	r.p.claudeAnswers(t, "exit 0") // delivered, but not confirmed
	if out := mustCLI(t, "delegate", "send", "reader", "again"); !strings.Contains(out, `"unknown"`) {
		t.Fatalf("send = %s", out)
	}
	if out, err := cloudResult(t, "reader"); err != nil || out.Result != "none" || out.Body != "" || out.Detail == "" {
		t.Fatalf("the old report was taken for the new one: %+v, %v", out, err)
	}
	r.report(t, 2, "TURN TWO")
	if out := mustCLI(t, "delegate", "wait", "reader", "--timeout", "10s"); !strings.Contains(out, `"done"`) {
		t.Fatalf("wait = %s", out)
	}
	if out, err := cloudResult(t, "reader"); err != nil || out.Body != "TURN TWO" || out.Detail != "" {
		t.Fatalf("result = %+v, %v", out, err)
	}
}

func TestCloudSend_RetriesAfterAnUnknownOutcome(t *testing.T) {
	r := newCloudReader(t)
	r.p.claudeAnswers(t, "exit 1")
	mustCLI(t, "delegate", "send", "reader", "again")
	r.report(t, 2, "TURN TWO") // it had arrived
	r.p.claudeAnswers(t, `printf 'Sent to cloud session.\nSession ID: %s\n' "$4"`)
	if out := mustCLI(t, "delegate", "send", "reader", "once more"); !strings.Contains(out, `"sent"`) {
		t.Fatalf("retry = %s", out)
	}
	if text := readText(t, filepath.Join(r.p.base, "message")); !strings.Contains(text, r.branch(3)) {
		t.Fatalf("the retry has no report identity of its own: %s", text)
	}
}

// A failed turn is where a stray push matters most.
func TestCloudResult_CollectsAFailedRun(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
echo '{"type":"thread.started","thread_id":"thread-1"}'
exit 1`)
	started := mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	work := publishCloudWork(t, p, started)
	extGit(t, p.code, "commit", "-q", "--allow-empty", "-m", "stray")
	stray := extGit(t, p.code, "rev-parse", "HEAD")
	extGit(t, p.code, "push", "-q", "origin", "main")
	var out cloudOut
	var err error
	for range 100 {
		if out, err = cloudResult(t, "remote"); out.Result != "none" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err == nil || out.Result != "failed" || out.Detail == "" {
		t.Fatalf("a failed run = %+v, %v", out, err)
	}
	if len(out.Commits) != 1 || out.Commits[0] != work || !strings.Contains(strings.Join(out.Strays, " "), "main "+stray) {
		t.Fatalf("the failure lost what was collected: %+v", out)
	}
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, "remote") {
		t.Fatalf("looking closed the failed worker: %s", out)
	}
}

func TestCloudReview_ReportsStrays(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
git -C "`+p.code+`" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m stray
git -C "`+p.code+`" push -q origin main
echo '{"type":"thread.started","thread_id":"thread-1"}'
[ ! -e "`+p.base+`/fail" ] || exit 1
echo '{"type":"item.completed","item":{"type":"agent_message","text":"reviewed"}}'
echo '{"type":"turn.completed"}'`)
	review := func() (string, error) {
		out, err := runCLI(t, "delegate", "run", "--work-item", id, "--", "codex", "exec", "--cloud", "Review")
		if sha := extGit(t, p.code, "rev-parse", "HEAD"); !strings.Contains(out, "main "+sha) {
			t.Errorf("the review's stray push is not reported: %s, %v", out, err)
		}
		if list := mustCLI(t, "delegate", "list", "--json"); strings.Contains(list, "cloud-") {
			t.Errorf("the review kept its slot: %s", list)
		}
		return out, err
	}
	if out, err := review(); err != nil || !strings.Contains(out, "reviewed") {
		t.Fatal(out, err)
	}
	p.write(t, "../../fail", "")
	if out, err := review(); err == nil {
		t.Fatalf("a failed review passed: %s", out)
	}
}

// countGit puts a git on the PATH that logs each ls-remote and fails the first ones.
func (p externalProject) countGit(t *testing.T, failures int) (calls func() int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(p.base, "ls-remote.log")
	p.script(t, "git", fmt.Sprintf(`case " $* " in *" ls-remote "*)
  echo call >>%q
  [ "$(wc -l <%q)" -gt %d ] || { echo "could not resolve host" >&2; exit 128; } ;;
esac
exec %q "$@"`, log, log, failures, real))
	return func() int {
		data, _ := os.ReadFile(log)
		return strings.Count(string(data), "\n")
	}
}

func TestCloudWait_RetriesATransientError(t *testing.T) {
	r := newCloudReader(t)
	r.report(t, 1, "TURN ONE")
	calls := r.p.countGit(t, 1)
	captureWaitExit(t)
	if out := mustCLI(t, "delegate", "wait", "reader", "--timeout", "20s"); !strings.Contains(out, `"done"`) {
		t.Fatalf("one failed call ended the wait: %s", out)
	}
	if calls() != 2 {
		t.Errorf("%d remote calls, want 2", calls())
	}
}

func TestCloudWait_AsksTheRemoteRarely(t *testing.T) {
	r := newCloudReader(t)
	calls := r.p.countGit(t, 1000)
	captureWaitExit(t)
	out := mustCLI(t, "delegate", "wait", "reader", "--timeout", "5s")
	if !strings.Contains(out, `"timeout"`) || !strings.Contains(out, "could not resolve host") {
		t.Errorf("the timeout does not name the last error: %s", out)
	}
	if n := calls(); n < 1 || n > 3 {
		t.Errorf("%d remote calls in 5 seconds", n)
	}
}

func TestCloudStop_EndsTheLocalCodexProcess(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
echo '{"type":"thread.started","thread_id":"thread-1"}'
echo $$ >"`+p.base+`/pid.new"; mv "`+p.base+`/pid.new" "`+p.base+`/pid"
exec sleep 60`)
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	pidFile := filepath.Join(p.base, "pid")
	for range 200 {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readText(t, pidFile)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	out := mustCLI(t, "delegate", "stop", "remote")
	if !strings.Contains(out, "local Codex process") || !strings.Contains(out, "by hand") {
		t.Errorf("stop does not say what happened to the process: %s", out)
	}
	if state := processState(pid); state != "" && state != "Z" {
		t.Fatalf("the local Codex process %d still runs (%s)", pid, state)
	}
}

func processState(pid int) string {
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if text := strings.TrimSpace(string(out)); text != "" {
		return text[:1]
	}
	return ""
}

// No spelling of a tool call may reach a vendor cloud beside the gate.
func TestCloudGate_RefusesEveryOtherSpelling(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	reached := filepath.Join(p.base, "reached")
	for _, tool := range []string{"codex", "claude", "ccx"} {
		p.script(t, tool, `[ "$1" = --version ] || echo "$@" >>"`+reached+`"`)
	}
	for _, argv := range [][]string{
		{"codex", "exec", "--json", "--cloud", "Review /home/bob/secret"},
		{"codex", "exec", "--cloud", "--json", "Review /home/bob/secret"},
		{"codex", "exec", "--env", "unproved", "--cloud", "Review"},
		{"codex", "exec", "--cloud=true", "Review"},
		{"codex", "--cloud", "exec", "Review"},
		{"codex", "e", "--cloud", "-m", "x", "Review"},
		{"codex", "exec", "resume", "--cloud", "thread-1", "Review"},
		{"codex", "review", "--cloud", "Review"},
		{"codex", "cloud", "exec", "--env", "unproved", "Review"},
		{"codex", "exec", "--model", "--", "--cloud", "Review"},
		{filepath.Join(p.base, "codex"), "exec", "--cloud", "Review"},
		{"claude", "-p", "Review", "--cloud", "session_x"},
		{"claude", "-p", "Review", "--cloud=session_x"},
		{"claude", "-p", "--remote", "Review"},
		{"ccx", "task", "--cloud", "Review"},
	} {
		if _, err := runCLI(t, append([]string{"delegate", "run", "--work-item", id, "--"}, argv...)...); err == nil {
			t.Errorf("%v was not refused", argv)
		}
	}
	if _, err := runCLI(t, "delegate", "spawn", "local", "--harness", "claude", "--work-item", id, "--", "--cloud", "Review"); err == nil || !strings.Contains(err.Error(), "--cloud") {
		t.Errorf("spawn with --cloud after -- = %v", err)
	}
	if data, err := os.ReadFile(reached); err == nil {
		t.Fatalf("a tool was reached:\n%s", data)
	}
}

// A flag before the prompt is routed like the plain form, with the same checks.
func TestCloudGate_RoutesAReview(t *testing.T) {
	_, root, id := cloudFixture(t)
	args := []string{"delegate", "run", "--work-item", id, "--", "codex", "exec", "--json", "--cloud", "Review"}
	if _, err := runCLI(t, args...); err == nil || !strings.Contains(err.Error(), "cloud probe") {
		t.Fatalf("an unproved environment = %v", err)
	}
	proveFixture(t, root)
	if out := mustCLI(t, args...); !strings.Contains(out, "checked") {
		t.Fatal(out)
	}
}

// A review is told to change nothing, so the command may not ask for tests or changes.
func TestCloudReview_GetsNoWorkerRules(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	codex := readText(t, filepath.Join(p.base, "codex"))
	p.script(t, "codex", `printf '%s' "$*" >"`+p.base+`/args"`+"\n"+codex)
	mustCLI(t, "delegate", "run", "--work-item", id, "--", "codex", "exec", "--cloud", "Review")
	brief := readText(t, filepath.Join(p.base, "args"))
	if !strings.Contains(brief, "Review only") || strings.Contains(brief, "failing tests") || strings.Contains(brief, "Report changes") {
		t.Fatalf("the review's brief:\n%s", brief)
	}
}

// Every flag that a cloud call does not use is refused by name, so that a new flag
// of spawn or run is never dropped in silence.
func TestCloudFlags_RefusesWhatItDoesNotUse(t *testing.T) {
	_, _, id := cloudFixture(t)
	for _, tc := range []struct {
		verb []string
		tail []string
		cmd  *cobra.Command
		used []string
	}{
		{[]string{"spawn", "w", "--cloud"}, nil, delegateSpawnCmd(), cloudSpawnFlags},
		{[]string{"run"}, []string{"--", "codex", "exec", "--cloud", "Review"}, delegateRunCmd(), cloudReviewFlags},
	} {
		for name, own := range flagArgs(tc.cmd) {
			if name == "" || slices.Contains(tc.used, name) {
				continue
			}
			_, err := runCLI(t, slices.Concat([]string{"delegate"}, tc.verb, []string{"--work-item", id}, own, tc.tail)...)
			if err == nil || !strings.Contains(err.Error(), "--"+name+" ") || !strings.Contains(err.Error(), "--work-item") {
				t.Errorf("%v with --%s = %v", tc.verb, name, err)
			}
		}
	}
}
