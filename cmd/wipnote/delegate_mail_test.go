package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// mailWorker opens an interactive row for w1 with a run folder and no pane,
// outside herdr.
func mailWorker(t *testing.T) (dir, run string) {
	t.Helper()
	dir = delegateSessionProject(t)
	t.Setenv("HERDR_ENV", "")
	row, err := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Open(delegationledger.Record{
		Mode: delegationledger.ModeInteractive, Harness: "claude", Name: "w1", WorkItem: "feat-0a1b2c3d",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := runstore.New(dir)
	rf, _ := store.CreateRun(row.ID)
	if err := session.WriteInfo(rf, session.Info{Run: row.ID, Name: "w1", Harness: "claude", Cwd: dir}); err != nil {
		t.Fatal(err)
	}
	return dir, row.ID
}

func TestDelegateWait_TimeoutRequiredAndExit124(t *testing.T) {
	mailWorker(t)
	if _, err := execDelegate(t, "wait", "w1"); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("no --timeout: %v", err)
	}
	cmd := delegateWaitCmd()
	var out strings.Builder
	cmd.SetOut(&out)
	code, err := runDelegateWait(cmd, "w1", 50*time.Millisecond)
	if err != nil || code != session.TimeoutExit {
		t.Fatalf("code %d err %v", code, err)
	}
	var res session.WaitResult
	if json.Unmarshal([]byte(out.String()), &res) != nil || res.Outcome != session.OutcomeTimeout {
		t.Fatalf("payload %q", out.String())
	}
}

// A watch must not repeat an end that wait already printed.
func TestDelegateWait_LeavesReceipt(t *testing.T) {
	dir, run := mailWorker(t)
	ledger := delegationledger.NewStore(filepath.Join(dir, ".wipnote"))
	if err := ledger.Close(run, delegationledger.CloseInfo{Reason: delegationledger.EndStop}); err != nil {
		t.Fatal(err)
	}
	cmd := delegateWaitCmd()
	cmd.SetOut(failingWriter{})
	if _, err := runDelegateWait(cmd, "w1", time.Second); err == nil {
		t.Fatal("a failed print reported success")
	}
	if row, _, _ := ledger.Get(run); row.NotifiedTask != "" {
		t.Fatalf("receipt %q without output", row.NotifiedTask)
	}
	var out strings.Builder
	cmd.SetOut(&out)
	if _, err := runDelegateWait(cmd, "w1", time.Second); err != nil || !strings.Contains(out.String(), "stopped") {
		t.Fatalf("wait %q err %v", out.String(), err)
	}
	if row, _, _ := ledger.Get(run); row.NotifiedTask != run {
		t.Fatalf("receipt %q, want %s", row.NotifiedTask, run)
	}
}

func TestDelegateResultQuestionsInbox(t *testing.T) {
	_, run := mailWorker(t)
	out, err := execDelegate(t, "result", "w1")
	if err != nil || !strings.Contains(out, `"result": "none"`) {
		t.Fatalf("result %q err %v", out, err)
	}
	out, err = execDelegate(t, "questions", "w1")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Fatalf("questions %q err %v", out, err)
	}
	t.Setenv(session.RunEnv, "")
	if _, err := execDelegate(t, "inbox"); err == nil || !strings.Contains(err.Error(), session.RunEnv) {
		t.Fatalf("inbox outside a worker: %v", err)
	}
	t.Setenv(session.RunEnv, run)
	out, err = execDelegate(t, "inbox")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Fatalf("inbox %q err %v", out, err)
	}
	if _, err := execDelegate(t, "send", "w1", "do it"); err == nil || !strings.Contains(err.Error(), "herdr") {
		t.Fatalf("send outside herdr: %v", err)
	}
}

func TestDelegateAnswer_ClearsQuestionAndRefusesStale(t *testing.T) {
	dir, run := mailWorker(t)
	store, _ := runstore.New(dir)
	t.Setenv(session.RunEnv, run)
	if _, err := execDelegate(t, "reply", "--ask", "--option", "yes", "Proceed?"); err == nil {
		// no task yet: reply needs one
		t.Fatal("reply --ask without a task should fail")
	}
	mb, _ := store.Mailbox("w1")
	task := runstore.NewMsgID()
	if _, err := mb.Post(runstore.Inbox, runstore.Message{ID: task, Run: run, From: "caller", To: "w1", Type: runstore.TypeTask, Turn: 1, Body: "go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := execDelegate(t, "reply", "--ask", "--option", "yes", "Proceed?"); err != nil {
		t.Fatal(err)
	}
	qid := task + "-q1"
	if out, _ := execDelegate(t, "questions", "w1"); !strings.Contains(out, qid) {
		t.Fatalf("questions %q", out)
	}
	out, err := execDelegate(t, "answer", "w1", qid, "yes")
	if err != nil || !strings.Contains(out, `"question": "`+qid+`"`) {
		t.Fatalf("answer %q err %v", out, err)
	}
	if out, _ := execDelegate(t, "questions", "w1"); strings.TrimSpace(out) != "[]" {
		t.Fatalf("still pending %q", out)
	}
	if _, err := execDelegate(t, "answer", "w1", qid, "again"); err == nil {
		t.Fatal("a second answer should be refused")
	}
}

// A file saved on Windows can start with a byte order mark, which is no part of the answer.
func TestDelegateAnswer_StripsOneByteOrderMark(t *testing.T) {
	dir, run := mailWorker(t)
	store, _ := runstore.New(dir)
	mb, _ := store.Mailbox("w1")
	t.Setenv(session.RunEnv, run)
	answer := func(text string, asFile bool) error {
		t.Helper()
		task := runstore.NewMsgID()
		if _, err := mb.Post(runstore.Inbox, runstore.Message{ID: task, Run: run, From: "caller", To: "w1", Type: runstore.TypeTask, Turn: 1, Body: "go"}); err != nil {
			t.Fatal(err)
		}
		if _, err := execDelegate(t, "reply", "--ask", "Proceed?"); err != nil {
			t.Fatal(err)
		}
		args := []string{"answer", "w1", task + "-q1", text}
		if asFile {
			path := filepath.Join(t.TempDir(), "answer.txt")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			args = append(args[:3], "--file", path)
		}
		_, err := execDelegate(t, args...)
		return err
	}
	for _, asFile := range []bool{false, true} {
		if err := answer("\ufeffyes, proceed", asFile); err != nil {
			t.Errorf("file %v: %v", asFile, err)
		}
		msgs, err := mb.Read(runstore.Inbox)
		if err != nil || len(msgs) == 0 || msgs[len(msgs)-1].Body != "yes, proceed" {
			t.Errorf("file %v: inbox %+v, %v", asFile, msgs, err)
		}
		for _, text := range []string{"\ufeff/teleport", "\ufeff\ufeffyes"} {
			if err := answer(text, asFile); !errors.Is(err, cloudgate.ErrRefused) {
				t.Errorf("file %v: %+q = %v, want a refusal", asFile, text, err)
			}
		}
		if err := answer("\ufeff", asFile); err == nil || !strings.Contains(err.Error(), "no answer text") {
			t.Errorf("file %v: a mark alone = %v", asFile, err)
		}
	}
}

func TestDelegateWatch_NoNameWatchesAll(t *testing.T) {
	mailWorker(t)
	code := captureWaitExit(t)
	out, err := execDelegate(t, "watch", "--timeout", "50ms")
	if err != nil || *code != session.TimeoutExit || !strings.Contains(out, "name=w1 state=") {
		t.Fatalf("exit %d err %v out %s", *code, err, out)
	}
}
