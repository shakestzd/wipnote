package hooks

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
)

// A harness that a worker's tool call starts inherits the run
// environment. Its hooks must not speak for the worker. These tests use real
// processes: this test process is the worker's harness, a hook is a child of
// it, and a nested harness is a child that runs its own hooks.

const (
	nestRoleEnv = "NEST_TEST_ROLE" // hook or harness
	nestCallEnv = "NEST_TEST_CALL" // JSON of nestCall, for a hook
	nestDone    = "hook done"      // what a harness prints after each hook
)

// nestCall is one hook call a helper process makes. Env carries the worker's
// environment past TestMain, which removes it.
type nestCall struct {
	SID, Kind, Harness, Message, Project string
	Transcript                           string // for the whole hooks, Stop and UserPromptSubmit
	Env                                  map[string]string
}

// TestDelegateNestHelper is the body of a helper process, not a test.
func TestDelegateNestHelper(t *testing.T) {
	switch os.Getenv(nestRoleEnv) {
	case "harness": // a harness runs each hook, one call per input line, as a child process
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			if out, err := nestCommand("hook", in.Text()).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			fmt.Println(nestDone)
		}
	case "hook":
		var c nestCall
		if err := json.Unmarshal([]byte(os.Getenv(nestCallEnv)), &c); err != nil {
			t.Fatal(err)
		}
		runNestCall(t, c)
	default:
		t.Skip("a helper process of the nested session tests")
	}
}

// runNestCall runs one hook in this process, a child of the harness.
func runNestCall(t *testing.T, c nestCall) {
	t.Helper()
	project := c.Project
	for k, v := range c.Env {
		t.Setenv(k, v)
	}
	ev := &CloudEvent{SessionID: c.SID, CWD: project, Harness: HarnessClaude, LastAssistantMessage: c.Message,
		TranscriptPath: c.Transcript}
	if c.Harness == "antigravity" {
		ev.Harness = HarnessAntigravity
	}
	switch c.Kind {
	case "Stop":
		if _, err := Stop(ev); err != nil {
			t.Fatal(err)
		}
	case "UserPromptSubmit":
		ev.Prompt = "go on"
		if _, err := UserPrompt(ev); err != nil {
			t.Fatal(err)
		}
	case "prompt":
		ClaimLaunchWorkItem(project, c.SID)
		recordDelegatePrompt(ev, project, c.SID)
	case "stop":
		DelegateStopReply = func(project, _, msg string) {
			_ = os.WriteFile(filepath.Join(project, "reply-"+c.SID), []byte(msg), 0o600)
		}
		recordDelegateHook(ev, project, c.SID, "stop")
		delegateStopReply(ev, project)
	case "tool_start":
		ev.ToolName, ev.ToolUseID = "Bash", "tu-"+c.SID
		recordDelegateToolStart(ev, project, c.SID)
	default:
		recordDelegateHook(ev, project, c.SID, c.Kind)
	}
}

func nestCommand(role, call string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestDelegateNestHelper$")
	cmd.Env = append(os.Environ(), nestRoleEnv+"="+role, nestCallEnv+"="+call)
	return cmd
}

// workerHook runs one hook of the worker's own harness, this process.
func workerHook(t *testing.T, project string, c nestCall) {
	t.Helper()
	if out, err := nestCommand("hook", c.encode(project)).CombinedOutput(); err != nil {
		t.Fatalf("%+v: %v\n%s", c, err, out)
	}
}

// nestedHook runs one hook of a harness that a tool call started, and ends
// that harness.
func nestedHook(t *testing.T, project string, c nestCall) {
	t.Helper()
	h := startHarness(t, project)
	h.hook(c)
	h.quit()
}

// harnessProc is another harness process, which lives until quit.
type harnessProc struct {
	t       *testing.T
	project string
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     *bufio.Scanner
}

func startHarness(t *testing.T, project string) *harnessProc {
	t.Helper()
	h := &harnessProc{t: t, project: project, cmd: nestCommand("harness", "")}
	in, err := h.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := h.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	h.in, h.out = in, bufio.NewScanner(out)
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.quit)
	return h
}

func (h *harnessProc) hook(c nestCall) {
	h.t.Helper()
	fmt.Fprintln(h.in, c.encode(h.project))
	var seen []string
	for h.out.Scan() {
		if h.out.Text() == nestDone {
			return
		}
		seen = append(seen, h.out.Text())
	}
	h.t.Fatalf("%+v: the harness ended: %s", c, strings.Join(seen, "\n"))
}

func (h *harnessProc) quit() {
	if h.cmd.ProcessState == nil {
		h.in.Close()
		_ = h.cmd.Wait()
	}
}

func (c nestCall) encode(project string) string {
	c.Project, c.Env = project, map[string]string{}
	for _, k := range []string{DelegateRunEnv, LaunchWorkItemEnv, "WIPNOTE_HARNESS"} {
		if v := os.Getenv(k); v != "" {
			c.Env[k] = v
		}
	}
	data, _ := json.Marshal(c)
	return string(data)
}

// originsOf lists "<sid> <kind> <origin>" of the run's events in seq order.
func originsOf(t *testing.T, runDir string) []string {
	t.Helper()
	bySeq := map[int]string{}
	files, _ := filepath.Glob(filepath.Join(runDir, "events-*.ndjson"))
	for _, f := range files {
		for _, l := range readDelegateLines(t, f) {
			origin, _ := l["origin"].(string)
			bySeq[int(l["seq"].(float64))] = strings.TrimSpace(l["sid"].(string) + " " + l["kind"].(string) + " " + origin)
		}
	}
	var out []string
	for i := 1; i <= len(bySeq); i++ {
		out = append(out, bySeq[i])
	}
	return out
}

func acked(mail, id string) bool {
	_, err := os.Lstat(filepath.Join(mail, "ack", id))
	return err == nil
}

// Every event names its origin, also in a new session of the same harness
// process (/clear, /new, /branch), whatever that harness writes before it.
func TestDelegateOrigin_WorkerAndNested(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	workerHook(t, project, nestCall{SID: "w1", Kind: "tool_start"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "session_start"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "stop"})
	nestedHook(t, project, nestCall{SID: "w1", Kind: "stop"}) // claude -p --resume <the worker's session>
	workerHook(t, project, nestCall{SID: "w2", Kind: "session_start"})
	want := []string{"w1 session_start worker", "w1 tool_start worker", "n1 session_start nested",
		"n1 stop nested", "w1 stop nested", "w2 session_start worker"}
	if got := originsOf(t, runDir); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("origins\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Without proof the event carries no origin and the reader decides: a wrong
// "nested" would leave the worker stuck.
func TestDelegateOrigin_UnknownIsLeftOut(t *testing.T) {
	t.Run("the first harness is gone", func(t *testing.T) {
		project, runDir, _ := delegateWorker(t)
		nestedHook(t, project, nestCall{SID: "a", Kind: "session_start"}) // its harness exits here
		workerHook(t, project, nestCall{SID: "b", Kind: "session_start"})
		if got := originsOf(t, runDir); len(got) != 2 || got[0] != "a session_start worker" || got[1] != "b session_start" {
			t.Fatalf("origins %v", got)
		}
	})
	t.Run("a run an older wipnote began", func(t *testing.T) {
		project, runDir, _ := delegateWorker(t)
		old := `{"v":1,"seq":1,"run":"x","kind":"session_start","sid":"w1"}` + "\n"
		if err := os.WriteFile(filepath.Join(runDir, "events-w1.ndjson"), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		nestedHook(t, project, nestCall{SID: "n1", Kind: "session_start"})
		workerHook(t, project, nestCall{SID: "w1", Kind: "stop"})
		if got := originsOf(t, runDir); len(got) != 3 || got[1] != "n1 session_start" || got[2] != "w1 stop" {
			t.Fatalf("origins %v", got)
		}
	})
}

// A nested prompt must not ack the worker's task: wait would take the turn
// before it for the task's own.
func TestNestedPrompt_DoesNotAck(t *testing.T) {
	project, _, mail := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	postInbox(t, mail, 1, "msg-00000000000001", "task")
	nestedHook(t, project, nestCall{SID: "n1", Kind: "prompt"})
	if acked(mail, "msg-00000000000001") {
		t.Fatal("the nested prompt acked the worker's task")
	}
	workerHook(t, project, nestCall{SID: "w1", Kind: "prompt"})
	if !acked(mail, "msg-00000000000001") {
		t.Fatal("the worker's own prompt must ack it")
	}
}

// A nested session never joins the row's worker_sessions; a /clear one does.
func TestNestedStart_DoesNotBind(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	ledger := delegationledger.NewStore(filepath.Join(project, ".wipnote"))
	run := filepath.Base(runDir)
	if _, err := ledger.Open(delegationledger.Record{ID: run, Mode: delegationledger.ModeInteractive, Harness: "claude", Name: "w1"}); err != nil {
		t.Fatal(err)
	}
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "session_start"})
	workerHook(t, project, nestCall{SID: "w2", Kind: "session_start"})
	r, _, err := ledger.Get(run)
	if err != nil || strings.Join(r.WorkerSessions, " ") != "w1 w2" {
		t.Fatalf("worker_sessions %v err %v, want w1 w2", r.WorkerSessions, err)
	}
}

// A nested session's last message is not the worker's answer.
func TestNestedStop_DoesNotSaveTheReply(t *testing.T) {
	project, _, _ := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "stop", Message: "nested"})
	workerHook(t, project, nestCall{SID: "w1", Kind: "stop", Message: "mine"})
	if _, err := os.Stat(filepath.Join(project, "reply-n1")); err == nil {
		t.Error("the nested final message was saved as the worker's result")
	}
	if got, _ := os.ReadFile(filepath.Join(project, "reply-w1")); string(got) != "mine" {
		t.Errorf("the worker's own reply %q, want it saved", got)
	}
}

// An agy session that a worker starts inherits the launch work item too. It
// must not claim it: agy sends no session end, so nothing would close that
// claim.
func TestNestedAgyPrompt_DoesNotClaimTheLaunchItem(t *testing.T) {
	project, _, _ := delegateWorker(t)
	t.Setenv("WIPNOTE_HARNESS", "antigravity")
	t.Setenv(LaunchWorkItemEnv, "feat-aaaa1111")
	workerHook(t, project, nestCall{SID: "w1", Kind: "prompt", Harness: "antigravity"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "prompt", Harness: "antigravity"})
	store := claimledger.NewStore(filepath.Join(project, ".wipnote"))
	if eps, err := store.ReadShard("w1"); err != nil || len(eps) != 1 {
		t.Errorf("the worker's claims %v err %v, want one", eps, err)
	}
	if eps, _ := store.ReadShard("n1"); len(eps) != 0 {
		t.Errorf("the nested session claimed the worker's item: %+v", eps)
	}
}

// workerGone replaces the pinned process with one that has exited.
func workerGone(t *testing.T, runDir string) {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	pin := strconv.Itoa(cmd.Process.Pid) + "@1\n"
	if err := os.WriteFile(filepath.Join(runDir, "harness.proc"), []byte(pin), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantOrigins(t *testing.T, runDir string, want ...string) {
	t.Helper()
	if got := originsOf(t, runDir); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("origins\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A nested harness that outlives its worker stays nested: it still acks,
// binds, answers and claims nothing. That holds in each session it has: its
// own, the next one after its /clear, and the worker's own session id
// (claude -p --resume), also when the worker spoke last in it.
func TestNestedHarness_OutlivesItsWorker(t *testing.T) {
	for name, sids := range map[string][2]string{
		"own session": {"n1", "n1"}, "its own /clear": {"n1", "n2"}, "the worker's session id": {"w1", "w1"},
	} {
		t.Run(name, func(t *testing.T) {
			project, runDir, mail := delegateWorker(t)
			workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
			nested := startHarness(t, project)
			nested.hook(nestCall{SID: sids[0], Kind: "session_start"})
			workerHook(t, project, nestCall{SID: "w1", Kind: "tool_start"})
			workerGone(t, runDir)

			postInbox(t, mail, 1, "msg-00000000000001", "task")
			t.Setenv("WIPNOTE_HARNESS", "antigravity")
			t.Setenv(LaunchWorkItemEnv, "feat-aaaa1111")
			ledger := delegationledger.NewStore(filepath.Join(project, ".wipnote"))
			if _, err := ledger.Open(delegationledger.Record{ID: filepath.Base(runDir), Mode: delegationledger.ModeInteractive, Harness: "claude", Name: "w1"}); err != nil {
				t.Fatal(err)
			}
			sid := sids[1]
			nested.hook(nestCall{SID: sid, Kind: "session_start"})
			nested.hook(nestCall{SID: sid, Kind: "prompt"})
			nested.hook(nestCall{SID: sid, Kind: "stop", Message: "nested"})
			if acked(mail, "msg-00000000000001") {
				t.Error("it acked the worker's task")
			}
			if _, err := os.Stat(filepath.Join(project, "reply-"+sid)); err == nil {
				t.Error("it saved its message as the worker's answer")
			}
			if r, _, _ := ledger.Get(filepath.Base(runDir)); len(r.WorkerSessions) != 0 {
				t.Errorf("it bound itself: %v", r.WorkerSessions)
			}
			if eps, _ := claimledger.NewStore(filepath.Join(project, ".wipnote")).ReadShard(sid); len(eps) != 0 {
				t.Errorf("it claimed the worker's item: %+v", eps)
			}
			wantOrigins(t, runDir, "w1 session_start worker", sids[0]+" session_start nested", "w1 tool_start worker",
				sid+" session_start nested", sid+" prompt nested", sid+" stop nested")
		})
	}
}

// Only the process that was nested stays nested. The worker's session id does
// not, though a nested harness used it.
func TestNestedMark_DoesNotStickToTheSession(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	nestedHook(t, project, nestCall{SID: "w1", Kind: "stop"})
	workerGone(t, runDir)
	workerHook(t, project, nestCall{SID: "w1", Kind: "stop"})
	wantOrigins(t, runDir, "w1 session_start worker", "w1 stop nested", "w1 stop")
}

// A person can run a worker's boot line again after its harness quit. Boot
// says that a new harness comes, and that one is the worker from then on,
// also when it resumes a session id that a nested harness used last. A
// leftover nested harness cannot take the place.
func TestDelegateBoot_NewHarnessTakesOver(t *testing.T) {
	for _, sid := range []string{"w2", "w1"} {
		t.Run("as "+sid, func(t *testing.T) {
			project, runDir, mail := delegateWorker(t)
			workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
			nestedHook(t, project, nestCall{SID: "w1", Kind: "stop"})
			leftover := startHarness(t, project)
			leftover.hook(nestCall{SID: "n1", Kind: "session_start"})
			workerGone(t, runDir)
			postInbox(t, mail, 1, "msg-00000000000001", "task")
			ExpectDelegateHarness(runDir)
			leftover.hook(nestCall{SID: "n1", Kind: "prompt"})
			workerHook(t, project, nestCall{SID: sid, Kind: "session_start"})
			leftover.hook(nestCall{SID: "n1", Kind: "stop"})
			if acked(mail, "msg-00000000000001") {
				t.Error("the leftover nested harness acked the task")
			}
			workerHook(t, project, nestCall{SID: sid, Kind: "prompt"})
			wantOrigins(t, runDir, "w1 session_start worker", "w1 stop nested", "n1 session_start nested", "n1 prompt nested",
				sid+" session_start worker", "n1 stop nested", sid+" prompt worker")
			if !acked(mail, "msg-00000000000001") {
				t.Error("the new harness's prompt must ack the task")
			}
			if pin, _ := os.ReadFile(filepath.Join(runDir, "harness.proc")); !strings.HasPrefix(string(pin), strconv.Itoa(os.Getpid())+"@") {
				t.Errorf("harness.proc %q, want the new harness's process", pin)
			}
		})
	}
}

// The mark names the pid and its start time, so a later process that gets
// the same pid is not nested.
func TestNestedMark_ReusedPidIsNotNested(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	h := startHarness(t, project)
	h.hook(nestCall{SID: "n1", Kind: "session_start"})
	marks, _ := filepath.Glob(filepath.Join(runDir, "nested-*"))
	head := "nested-" + strconv.Itoa(h.cmd.Process.Pid) + "-"
	if len(marks) != 1 || !strings.HasPrefix(filepath.Base(marks[0]), head) {
		t.Fatalf("marks %v, want one that starts with %s", marks, head)
	}
	if err := os.Rename(marks[0], filepath.Join(runDir, head+"1")); err != nil { // an earlier process with this pid
		t.Fatal(err)
	}
	workerGone(t, runDir)
	ExpectDelegateHarness(runDir)
	h.hook(nestCall{SID: "w2", Kind: "session_start"})
	wantOrigins(t, runDir, "w1 session_start worker", "n1 session_start nested", "w2 session_start worker")
}

// A second boot while the worker still runs does not take its place.
func TestDelegateBoot_KeepsALiveWorker(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	ExpectDelegateHarness(runDir)
	nestedHook(t, project, nestCall{SID: "x", Kind: "session_start"})
	workerHook(t, project, nestCall{SID: "w1", Kind: "prompt"})
	wantOrigins(t, runDir, "w1 session_start worker", "x session_start nested", "w1 prompt worker")
}
