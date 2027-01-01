package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// queueProject is a project in a herdr pane with one feature, a machine too
// busy to start a worker, and its spawn queue.
func queueProject(t *testing.T) (dir, item string, q *spawnqueue.Queue) {
	t.Helper()
	dir = delegateSessionProject(t)
	t.Chdir(dir)
	item = workitem.GenerateID("feature", t.Name())
	writeFeature(t, filepath.Join(dir, ".wipnote"), item)
	inHerdrPane(t, "w1:p1")
	fakeLoad(t, session.MachineLoad{PerCore: 99, FreeSwapMiB: -1}, nil)
	store, err := runstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, item, spawnqueue.New(store.Root())
}

// recordingStarter stands in for the real starter: it records each start.
type recordingStarter struct {
	session.QueueStarter
	started []spawnqueue.Request
	// boot, when set, makes the start real enough to follow: it opens the
	// run and boots it. RunState then reads the real run.
	boot func(spawnqueue.Request)
}

func (s *recordingStarter) Start(_ context.Context, r spawnqueue.Request) error {
	s.started = append(s.started, r)
	if s.boot != nil {
		s.boot(r)
	}
	return nil
}

// A run it started has a row and has not booted yet.
func (s *recordingStarter) RunState(run string) (spawnqueue.RunState, error) {
	if s.boot != nil {
		return s.QueueStarter.RunState(run)
	}
	for _, r := range s.started {
		if r.RunID == run {
			return spawnqueue.RunUnbooted, nil
		}
	}
	return spawnqueue.RunNone, nil
}

func useRecordingStarter(t *testing.T) *recordingStarter {
	t.Helper()
	rec, old := &recordingStarter{}, newQueueStarter
	t.Cleanup(func() { newQueueStarter = old })
	newQueueStarter = func(errOut io.Writer, wipnoteDir string) (spawnqueue.Starter, error) {
		st, err := queueStarter(errOut, wipnoteDir)
		rec.QueueStarter = st
		return rec, err
	}
	return rec
}

func TestSpawnQueue_SavesARefusedStartAndWritesNoRun(t *testing.T) {
	dir, item, q := queueProject(t)
	out, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--brief", "hello", "--queue")
	if err != nil {
		t.Fatalf("%s %v", out, err)
	}
	var got queuedStart
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &got); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	es, _ := q.List()
	if len(es) != 1 || got.Status != "waiting" || got.Queue != es[0].ID || !strings.Contains(got.Reason, "load 99") {
		t.Fatalf("result %+v entries %+v", got, es)
	}
	if s := es[0].Spec; s.Name != "w1" || s.WorkItem != item || s.Brief != "hello" || s.Cwd != dir || s.CallerSession != "sess-delegate-spawn-test" {
		t.Fatalf("spec %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, ".wipnote", "delegations.html")); err == nil {
		t.Fatal("a waiting start wrote a ledger row")
	}
	if fi, _ := os.Stat(q.Path()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("queue file mode %v", fi.Mode())
	}
}

func TestSpawnQueue_Refusals(t *testing.T) {
	_, item, q := queueProject(t)
	base := []string{"spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"}
	secret := "AKIA" + "IOSFODNN7EXAMPLE"
	for want, extra := range map[string][]string{
		"load guard":     {"--force-load"},
		"--resume":       {"--resume", "old"},
		"looks like":     {"--brief", "use the key " + secret + " to sign in"},
		"invalid worker": nil, // set below
		"already waits":  nil,
	} {
		args := append(append([]string(nil), base...), extra...)
		switch want {
		case "invalid worker":
			args[1] = "W1"
		case "already waits":
			if _, err := execDelegate(t, base...); err != nil {
				t.Fatal(err)
			}
		}
		_, err := execDelegate(t, args...)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if es, _ := q.List(); len(es) != 1 {
		t.Fatalf("entries %+v", es)
	}
}

func TestSpawnQueue_RefusesWhereThereIsNoTerminal(t *testing.T) {
	_, item, q := queueProject(t)
	t.Setenv("HERDR_ENV", "")
	_, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue")
	if err == nil || !strings.Contains(err.Error(), "herdr") || q.Pending() {
		t.Fatalf("err %v, pending %v", err, q.Pending())
	}
}

func TestSpawnQueue_ALaterVerbStartsTheWorkerOnce(t *testing.T) {
	_, item, q := queueProject(t)
	rec := useRecordingStarter(t)
	if _, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"); err != nil {
		t.Fatal(err)
	}
	if len(rec.started) != 0 {
		t.Fatal("started under load")
	}
	fakeLoad(t, session.MachineLoad{FreeSwapMiB: -1}, nil)
	out, err := execDelegate(t, "list")
	if err != nil || len(rec.started) != 1 || !strings.Contains(out, "queued start w1 started") {
		t.Fatalf("%q err %v started %d", out, err, len(rec.started))
	}
	if r := rec.started[0]; !runstore.ValidRunID(r.RunID) || r.Spec.Name != "w1" {
		t.Fatalf("request %+v", r)
	}
	if _, err := execDelegate(t, "list"); err != nil || len(rec.started) != 1 {
		t.Fatalf("a second verb started it again: %d, %v", len(rec.started), err)
	}
	if e, _ := q.List(); len(e) != 1 || e[0].State != spawnqueue.StateStarted {
		t.Fatalf("entries %+v", e)
	}
}

func TestSpawnQueue_AFailedDrainReportsAndDoesNotBreakTheVerb(t *testing.T) {
	_, item, q := queueProject(t)
	if _, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"); err != nil {
		t.Fatal(err)
	}
	lock := q.Path() + ".lock"
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := execDelegate(t, "list")
	if err != nil || !strings.Contains(out, "warning: spawn queue") || !strings.Contains(out, "no open delegation runs") {
		t.Fatalf("%q err %v", out, err)
	}
}

func TestSpawnQueue_ListStatusAndCancel(t *testing.T) {
	dir, item, q := queueProject(t)
	if _, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"); err != nil {
		t.Fatal(err)
	}
	out, err := execDelegate(t, "queue")
	if err != nil || !strings.Contains(out, "w1") || !strings.Contains(out, "waiting") || !strings.Contains(out, "load 99") || !strings.Contains(out, "no wipnote process runs") {
		t.Fatalf("%q err %v", out, err)
	}
	lines := strings.Join(spawnQueueLines(dir), "\n")
	if !strings.Contains(lines, "w1") || !strings.Contains(lines, "load 99") || !strings.Contains(lines, "no wipnote process runs") {
		t.Fatalf("status lines %q", lines)
	}
	if out, err := execDelegate(t, "queue", "cancel", "w1"); err != nil || !strings.Contains(out, "cancelled") {
		t.Fatalf("%q err %v", out, err)
	}
	if q.Pending() || len(spawnQueueLines(dir)) != 0 {
		t.Fatal("the cancelled start is still listed")
	}
	if _, err := execDelegate(t, "queue", "cancel", "w1"); err == nil {
		t.Fatal("cancelled twice")
	}
}

func TestQueuedSpawnOptions_CarryTheSavedCaller(t *testing.T) {
	dir, item, _ := queueProject(t)
	spec := spawnqueue.Spec{Name: "w1", Harness: "claude", WorkItem: item, Brief: "hello", Model: "haiku",
		Cwd: filepath.Join(dir, "sub"), CallerSession: "sess-gone", CallerLabel: "main"}
	t.Setenv("WIPNOTE_SESSION_ID", "sess-draining")
	o, err := queuedSpawnOptions(filepath.Join(dir, ".wipnote"), spec)
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != "w1" || o.WorkItem != item || o.Brief != "hello" || o.Model != "haiku" || o.Cwd != spec.Cwd || o.Root != dir ||
		o.CallerSession != "sess-gone" || o.CallerLabel != "main" || o.CallerPane != "" {
		t.Fatalf("options %+v", o)
	}
	if line := o.BootLine("dlg-0123456789ab"); !strings.Contains(line, "sess-gone") || strings.Contains(line, "sess-draining") {
		t.Fatalf("boot line %q", line)
	}
}

// A worker's own commands start nobody else's workers, and a drain runs them.
func TestSpawnQueue_RefusesInsideAWorkerBeforeAnythingIsSaved(t *testing.T) {
	_, item, q := queueProject(t)
	t.Setenv(session.RunEnv, "dlg-0123456789ab")
	_, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue")
	if err == nil || !strings.Contains(err.Error(), "worker") || q.Pending() {
		t.Fatalf("err %v, saved %v", err, q.Pending())
	}
}
