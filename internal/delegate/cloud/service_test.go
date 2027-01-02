package cloud

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// slowAdapter is a worker that is ready for a turn, and whose send runs onSend.
type slowAdapter struct{ onSend func() }

func (slowAdapter) Start(context.Context, StartRequest) (Session, error) {
	return Session{}, errors.New("not used")
}
func (slowAdapter) Look(context.Context, string) (Session, error) {
	return Session{State: StateStarted}, nil
}
func (a slowAdapter) FollowUp(context.Context, string, string, cloudgate.Pass) (Session, error) {
	a.onSend()
	return Session{State: StateStarted}, nil
}
func (slowAdapter) Halt(string) (bool, error) { return false, nil }

const provedDefinition = "name: app\nnetwork: limited\ncodex_environment: env-one\nclaude_environment: env-two\n"

// newService is a service on e's store with one open Codex row and its run.
func newService(t *testing.T, e env) (*Service, delegationledger.Record) {
	t.Helper()
	store := filepath.Dir(e.claude.Store.Root())
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	svc := NewService(session.Deps{Store: e.claude.Store, Ledger: delegationledger.NewStore(store)})
	writeTestFile(t, filepath.Join(store, EnvironmentFile), provedDefinition)
	e1, err := svc.readSetup("codex")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, e1.path, `{"hash":"`+e1.hash+`","passed":true}`)
	row, err := svc.Deps.Ledger.Open(delegationledger.Record{ID: testRun, Mode: delegationledger.ModeCloud, Name: "remote", Harness: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.claude.Store.CreateRun(testRun); err != nil {
		t.Fatal(err)
	}
	return svc, row
}

func (svc *Service) open(t *testing.T) bool {
	t.Helper()
	r, _, err := svc.Deps.Ledger.Get(testRun)
	if err != nil {
		t.Fatal(err)
	}
	return r.IsOpen()
}

// The row must not close while a turn goes out, and no turn may go out after it.
func TestService_SendAndStopShareOneLock(t *testing.T) {
	svc, row := newService(t, newEnv(t, ""))
	stopped := make(chan error, 1)
	sends := 0
	svc.Adapter = func(string) Adapter {
		return slowAdapter{func() {
			sends++
			go func() {
				_, err := svc.Stop(context.Background(), row)
				stopped <- err
			}()
			time.Sleep(200 * time.Millisecond)
			if !svc.open(t) {
				t.Error("the row closed under a turn that was being sent")
			}
		}}
	}
	if _, err := svc.Send(context.Background(), row, "go"); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil || svc.open(t) {
		t.Fatalf("stop = %v, open = %v", err, svc.open(t))
	}
	// row was read before the stop, as by a send that started first.
	if _, err := svc.Send(context.Background(), row, "go"); err == nil || !strings.Contains(err.Error(), "closed") || sends != 1 {
		t.Fatalf("a send with a stale row = %v, %d sends", err, sends)
	}
}

func TestService_NoStartOrSendWithoutProof(t *testing.T) {
	svc, row := newService(t, newEnv(t, ""))
	svc.Adapter = func(string) Adapter { return slowAdapter{func() { t.Error("sent") }} }
	store := filepath.Dir(svc.Deps.Store.Root())
	if err := os.Remove(filepath.Join(store, "cloud-proof-codex.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(context.Background(), row, "go"); err == nil || !strings.Contains(err.Error(), "cloud probe --harness codex") {
		t.Errorf("send = %v", err)
	}
	for _, harness := range []string{"codex", "claude"} {
		if _, _, err := svc.Start(context.Background(), WorkerRequest{Harness: harness, Brief: "go", Base: "main"}); err == nil || !strings.Contains(err.Error(), "cloud probe --harness "+harness) {
			t.Errorf("start %s = %v", harness, err)
		}
	}
}

func TestRoom_CapsCloudRunsOnly(t *testing.T) {
	rows := make([]delegationledger.Record, MaxWorkers)
	for mode, full := range map[string]bool{delegationledger.ModeInteractive: false, delegationledger.ModeCloud: true} {
		for i := range rows {
			rows[i].Mode = mode
		}
		if err := room(rows, "new"); (err != nil) != full {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

// codexRun is a run whose record is s, as another process left it.
func codexRun(t *testing.T, s Session) (*Codex, *runstore.RunFolder) {
	t.Helper()
	e := newEnv(t, "")
	run, err := e.claude.Store.CreateRun(testRun)
	if err != nil {
		t.Fatal(err)
	}
	s.Branch, s.Commit = "main", "c0"
	if _, err := update(run, func(Session) (Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	return &Codex{Store: e.claude.Store}, run
}

// The process id is saved before the turn goes out, so a turn without one never did.
func TestCodex_ACrashBeforeTheSendLeavesAnUnsentTurn(t *testing.T) {
	cut := Session{State: StateRunning, Pending: ReasonSending, ReportTurn: 2, SessionID: "thread-1"}
	c, _ := codexRun(t, cut)
	if halted, err := c.Halt(testRun); err != nil || halted {
		t.Errorf("Halt = %v, %v", halted, err)
	}
	c, _ = codexRun(t, cut)
	s, err := c.Look(context.Background(), testRun)
	if err != nil || s.State != StateFailed || s.Reason != ReasonNotSent || s.Pending != "" {
		t.Errorf("Look = %+v, %v", s, err)
	}
	// It was killed after it saved the id. The process saw its input end.
	d, run := codexRun(t, Session{State: StateRunning, Process: "1999999999@1", ReportTurn: 2, SessionID: "thread-1"})
	exit, ran := filepath.Join(run.Dir(), runstore.FileCloudExit), filepath.Join(t.TempDir(), "ran")
	if out, err := exec.Command("sh", "-c", turnLine, "sh", filepath.Join(run.Dir(), runstore.FileRawLog), exit, "touch", ran).CombinedOutput(); err != nil {
		t.Fatalf("turnLine: %v: %s", err, out)
	}
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the turn ran: %v", err)
	}
	if s, err := d.Look(context.Background(), testRun); err != nil || s.Reason != ReasonNotSent {
		t.Errorf("Look at a turn that was never let go = %+v, %v", s, err)
	}
}

// Nothing goes out when the process id cannot be saved.
func TestCodex_AHeldTurnRunsNothing(t *testing.T) {
	_, run := codexRun(t, Session{State: StateStarted, SessionID: "thread-1", URL: "u"})
	sent := filepath.Join(t.TempDir(), "sent")
	bad := Session{State: StateRunning} // no branch, so it cannot be saved
	if err := sendHeld(run, &bad, t.TempDir(), []string{"touch", sent}); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(sent); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the turn went out: %v", err)
	}
}

func TestCodex_ALostProcessFailsTheTurn(t *testing.T) {
	c, run := codexRun(t, Session{State: StateRunning, Process: "1999999999@1", ReportTurn: 1})
	if err := run.WriteFile(runstore.FileRawLog, []byte(`{"type":"thread.started","thread_id":"thread-1"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	s, err := c.Look(context.Background(), testRun)
	if err != nil || s.State != StateFailed || s.Reason != ReasonProcessGone || s.SessionID != "thread-1" {
		t.Fatalf("Look = %+v, %v", s, err)
	}
}

func TestClaude_ASendThatNeverRanKeepsTheTurn(t *testing.T) {
	e := newEnv(t, "created abc")
	r := e.request()
	r.Managed = true
	if _, err := e.claude.Start(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	run, err := e.claude.Store.Run(testRun)
	if err != nil {
		t.Fatal(err)
	}
	before, err := update(run, func(s Session) (Session, error) { s.Body = "first"; return s, nil })
	if err != nil {
		t.Fatal(err)
	}
	e.claude.SendTimeout = time.Nanosecond // it is over before claude starts
	if _, err := e.claude.FollowUp(context.Background(), testRun, "go", cloudgate.Grant()); err == nil {
		t.Fatal("a send that never ran was not an error")
	}
	if now, err := load(run); err != nil || now != before {
		t.Fatalf("record = %+v, %v, want %+v", now, err, before)
	}
}
