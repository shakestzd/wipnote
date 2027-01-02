package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/db/dbtest"
	"github.com/shakestzd/wipnote/core/hooks"
)

const (
	loopItem   = "item"
	workerMark = "WORKER "
)

// TestHelperClaimWorker is not a test: it is the container worker process.
// Container mode is process-wide, so a worker cannot share the host's process.
// It reads "<command> <run>" lines and answers each with one WORKER line.
func TestHelperClaimWorker(t *testing.T) {
	dir := os.Getenv("HELPER_CLAIM_WORKER")
	if dir == "" {
		t.Skip("helper process only")
	}
	// TestMain points these at a sandbox. The hook must find the project from
	// the event's folder, as a harness's hook does.
	for _, k := range []string{"WIPNOTE_PROJECT_DIR", "CLAUDE_PROJECT_DIR", "WIPNOTE_DB_PATH"} {
		os.Unsetenv(k)
	}
	os.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		command, run, _ := strings.Cut(in.Text(), " ")
		os.Setenv(containerwrite.RunEnv, run)
		fmt.Printf("%s%v\n", workerMark, claimWorkerDo(dir, command, run))
	}
}

// claimWorkerDo runs one worker step: start the item, write a file through the
// real PreToolUse hook, or end the session.
func claimWorkerDo(dir, command, run string) error {
	s, sid := claimledger.NewStore(dir), "w-"+run
	e := claimledger.Episode{SessionID: sid, AgentID: "__root__", WorkItemID: loopItem}
	switch command {
	case "start":
		_, _, err := s.Open(sid, e, claimledger.Sharing{Forced: true})
		return err
	case "write":
		return claimWorkerWrite(filepath.Dir(dir), sid, run)
	case "end":
		_, err := s.CloseAllForSession(sid, sid, claimledger.OutcomeAbandoned, time.Now())
		return err
	}
	return fmt.Errorf("unknown command %q", command)
}

func claimWorkerWrite(project, sid, run string) error {
	path := filepath.Join(project, run+".txt")
	res, err := hooks.PreToolUse(&hooks.CloudEvent{SessionID: sid, CWD: project, HookEventName: "PreToolUse",
		ToolName: "Write", ToolInput: map[string]any{"file_path": path, "content": run}})
	if err != nil {
		return err
	}
	if out, _ := json.Marshal(res); bytes.Contains(out, []byte("deny")) || bytes.Contains(out, []byte("block")) {
		return fmt.Errorf("denied: %s", out)
	}
	return os.WriteFile(path, []byte(run), 0o600)
}

// claimWorker is the host's end of one worker process.
type claimWorker struct {
	in  io.WriteCloser
	out *bufio.Scanner
}

func startClaimWorker(t *testing.T, dir string) *claimWorker {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestHelperClaimWorker$")
	c.Env = append(os.Environ(), "HELPER_CLAIM_WORKER="+dir)
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); _ = c.Wait() })
	return &claimWorker{in, bufio.NewScanner(out)}
}

// do sends one command and returns the worker's answer, "<nil>" for success.
func (w *claimWorker) do(command, run string) string {
	fmt.Fprintln(w.in, command, run)
	for w.out.Scan() {
		if answer, ok := strings.CutPrefix(w.out.Text(), workerMark); ok {
			return answer
		}
	}
	return "worker process ended"
}

// loopRun creates the folder of run number i.
func loopRun(t *testing.T, dir string, i int) (id, path string) {
	t.Helper()
	id = fmt.Sprintf("dlg-%012x", i+1)
	path = filepath.Join(dir, "delegate", "runs", id)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return id, path
}

// Every read during a fold that moves the item to a worker finds one owner.
func TestProjectionDuringFold(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".wipnote")
	s := claimledger.NewStore(dir)
	db, err := dbtest.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e, _, err := s.Open("a", claimledger.Episode{SessionID: "a", AgentID: "root", WorkItemID: loopItem})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	defer func() { close(stop); <-done }()
	go func() {
		defer close(done)
		for {
			if _, err := currentProjection(db, dir); err != nil {
				t.Error(err)
				return
			}
			rows, err := s.ReadActiveShards()
			if err != nil || len(rows) != 1 {
				t.Error(rows, err)
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	w := startClaimWorker(t, dir)
	for i := range 16 {
		id, run := loopRun(t, dir, i)
		if got := w.do("start", id); got != "<nil>" {
			t.Fatal(got)
		}
		if n, _, err := s.FoldProposals(run, claimledger.Sharing{Transfer: e.ID}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		rows, err := s.ReadActiveShards()
		if err != nil || len(rows) != 1 || rows[0].SessionID != "w-"+id {
			t.Fatal(rows, err)
		}
		e = rows[0]
	}
}

// ownershipLoop runs writers and readers of one item against each other.
type ownershipLoop struct {
	t    *testing.T
	dir  string
	s    *claimledger.Store
	stop chan struct{}
	wg   sync.WaitGroup

	reads, transfers, superseded, refused, folded, stale, finished atomic.Int64
}

func (l *ownershipLoop) run(step func(i int)) {
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		for i := 0; !l.t.Failed(); i++ {
			select {
			case <-l.stop:
				return
			default:
				step(i)
			}
		}
	}()
}

// owner reads the one open claim on the item and fails on any other count.
func (l *ownershipLoop) owner() claimledger.Episode {
	rows, err := l.s.ReadActiveShards()
	l.reads.Add(1)
	if err != nil || len(rows) != 1 {
		l.t.Errorf("owners %+v, %v", rows, err)
		return claimledger.Episode{}
	}
	return rows[0]
}

// transfer moves the item to a new host session, unless a writer got there
// first, and then ends the session that lost it.
func (l *ownershipLoop) transfer(i int) {
	l.transferFrom(l.owner(), fmt.Sprintf("host-%d", i))
	time.Sleep(time.Duration(5+i%25) * time.Millisecond)
}

func (l *ownershipLoop) transferFrom(from claimledger.Episode, sid string) {
	_, _, err := l.s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: loopItem}, claimledger.Sharing{Transfer: from.ID})
	switch {
	case errors.Is(err, claimledger.ErrHeld):
		l.superseded.Add(1)
	case err != nil:
		l.t.Error(err)
	default:
		l.transfers.Add(1)
		if _, err := l.s.CloseAllForSession(from.SessionID, from.SessionID, claimledger.OutcomeAbandoned, time.Now()); err != nil {
			l.t.Error(err)
		}
	}
}

func (l *ownershipLoop) foreignOpen(i int) {
	sid := fmt.Sprintf("foreign-%d", i)
	_, _, err := l.s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: loopItem})
	if !errors.Is(err, claimledger.ErrHeld) {
		l.t.Errorf("foreign start: %v", err)
	}
	l.refused.Add(1)
	time.Sleep(3 * time.Millisecond)
}

type workerSchedule int

const (
	raceHost workerSchedule = iota
	retryRefused
	finishRefused
)

// work is one container worker's run: start the item, write a file, fold. A
// stale start blocks the next write, and starting again makes it current.
func (l *ownershipLoop) work(w *claimWorker, i int, schedule workerSchedule) {
	id, run := loopRun(l.t, l.dir, i)
	for attempt := 0; ; attempt++ {
		for _, step := range []string{"start", "write"} {
			if got := w.do(step, id); got != "<nil>" {
				l.t.Errorf("worker %s: %s", step, got)
				return
			}
		}
		from := l.owner()
		forceRefusal := schedule != raceHost && attempt == 0
		if forceRefusal {
			// Move after selecting the transfer, before the host applies it.
			l.transferFrom(from, "moved-"+id)
		}
		_, _, err := l.s.FoldProposals(run, claimledger.Sharing{Transfer: from.ID})
		if err == nil {
			if forceRefusal {
				l.t.Fatal("fold accepted a superseded transfer")
			}
			if schedule == retryRefused {
				l.movePastWorker(from, id)
			}
			break
		}
		if !claimledger.OnlyRefusals(err) {
			l.t.Error(err)
			return
		}
		l.stale.Add(1)
		if schedule == finishRefused || attempt > 0 {
			l.endRefused(run)
			return
		}
		if got := w.do("write", id); !strings.Contains(got, "refused") {
			l.t.Errorf("write after a refused claim: %s", got)
			return
		}
	}
	l.endFolded(w, id, run)
}

// Wait for the host to move on before ending the worker's session.
func (l *ownershipLoop) endFolded(w *claimWorker, id, run string) {
	l.folded.Add(1)
	if _, err := os.Stat(filepath.Join(filepath.Dir(l.dir), id+".txt")); err != nil {
		l.t.Error(err)
	}
	for l.owner().SessionID == "w-"+id && !l.t.Failed() {
		select {
		case <-l.stop:
			return
		case <-time.After(time.Millisecond):
		}
	}
	// The item moved on. The worker's own end must not touch its new owner.
	if got := w.do("end", id); got != "<nil>" {
		l.t.Error(got)
	}
	if _, _, err := l.s.FoldProposals(run, claimledger.Sharing{}); err != nil {
		l.t.Error(err)
	}
}

// A late transfer using the previous owner must leave the worker in charge.
func (l *ownershipLoop) movePastWorker(previous claimledger.Episode, id string) {
	l.transferFrom(previous, "late-"+id)
	worker := l.owner()
	if worker.SessionID != "w-"+id {
		l.t.Fatalf("expected worker %s, got %+v", id, worker)
	}
	l.transferFrom(worker, "next-"+id)
}

// endRefused ends a run whose last start the host refused. The host finishes
// the proposal, and the finished worker never becomes an owner.
func (l *ownershipLoop) endRefused(run string) {
	_, _, err := l.s.FoldProposals(run, claimledger.Sharing{Transfer: l.owner().ID, RunEnded: time.Now()})
	if err == nil || !claimledger.OnlyRefusals(err) || l.s.Unsettled(run) {
		l.t.Errorf("last proposal not finished: %v", err)
	}
	if sid := l.owner().SessionID; sid == "w-"+filepath.Base(run) {
		l.t.Errorf("finished worker %s owns the item", sid)
	}
	l.finished.Add(1)
}

// Transfers, foreign starts, session ends and a container worker that starts
// the item, writes a file and folds all run at once. No reader, in the ledger
// or the database, ever finds zero or two owners.
func TestOwnershipLoop(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".wipnote")
	l := &ownershipLoop{t: t, dir: dir, s: claimledger.NewStore(dir), stop: make(chan struct{})}
	if _, _, err := l.s.Open("first", claimledger.Episode{SessionID: "first", AgentID: "root", WorkItemID: loopItem}); err != nil {
		t.Fatal(err)
	}
	db, err := dbtest.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := startClaimWorker(t, dir)
	// Drive both refusal paths before racing the writers. The first worker
	// retries and folds. The second exits with its refusal still pending.
	l.foreignOpen(0)
	l.work(w, 0, retryRefused)
	l.work(w, 1, finishRefused)
	if l.folded.Load() != 1 || l.stale.Load() != 2 || l.finished.Load() != 1 ||
		l.transfers.Load() != 3 || l.superseded.Load() != 1 {
		t.Fatal("ordered transfers missed a case")
	}
	l.run(l.transfer)
	l.run(l.foreignOpen)
	l.run(func(i int) { l.work(w, i+2, raceHost) })
	l.run(func(int) { l.owner() })
	l.run(func(int) {
		if _, err := currentProjection(db, dir); err != nil {
			t.Error(err)
		}
	})
	time.Sleep(5 * time.Second)
	close(l.stop)
	l.wg.Wait()
	t.Logf("reads=%d transfers=%d superseded=%d foreign refused=%d folded=%d stale=%d finished by the host=%d",
		l.reads.Load(), l.transfers.Load(), l.superseded.Load(), l.refused.Load(), l.folded.Load(), l.stale.Load(), l.finished.Load())
}
