package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/db/dbtest"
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
	os.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		command, run, _ := strings.Cut(in.Text(), " ")
		os.Setenv(containerwrite.RunEnv, run)
		fmt.Printf("%s%v\n", workerMark, claimWorkerDo(dir, command, run))
	}
}

func claimWorkerDo(dir, command, run string) error {
	s, sid := claimledger.NewStore(dir), "w-"+run
	e := claimledger.Episode{SessionID: sid, AgentID: "__root__", WorkItemID: loopItem}
	switch command {
	case "open":
		_, _, err := s.Open(sid, e, claimledger.Sharing{Forced: true})
		return err
	}
	return fmt.Errorf("unknown command %q", command)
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
		if got := w.do("open", id); got != "<nil>" {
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
