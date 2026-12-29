package cloud

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFollowUp_ReachesTheStoredSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc123")
	e.mustStart(StateStarted)
	message := "Now $(rm x) 'run' the tests"
	if err := e.claude.FollowUp(context.Background(), testRun, message); err != nil {
		t.Fatal(err)
	}
	if e.read("message") != message || e.read("target") != "session_abc123" {
		t.Fatalf("claude got %q for %q", e.read("message"), e.read("target"))
	}
}

func TestFollowUp_ReportsWhatWentWrong(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc123")
	e.mustStart(StateStarted)
	send := func(m string) error { return e.claude.FollowUp(context.Background(), testRun, m) }
	e.file("reply", "echo 'Error: Session not found'; exit 1")
	if err := send("go"); err == nil || !strings.Contains(err.Error(), "exit status 1") || strings.Contains(err.Error(), "not found") {
		t.Errorf("a refused send = %v", err)
	}
	e.file("reply", "echo hello")
	if err := send("go"); err == nil || !strings.Contains(err.Error(), "did not confirm") || strings.Contains(err.Error(), "hello") {
		t.Errorf("an unknown answer = %v", err)
	}
	if err := send("token=hunter2hunter2"); !errors.Is(err, ErrText) {
		t.Errorf("a secret = %v", err)
	}
	e.file("reply", "exec sleep 30")
	e.claude.SendTimeout = 200 * time.Millisecond
	began := time.Now()
	if err := send("go"); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 10*time.Second {
		t.Errorf("a stuck send = %v after %s", err, time.Since(began))
	}
}

func TestFollowUp_WantsTheWholeStoredID(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	e.mustStart(StateStarted)
	for _, reply := range []string{
		"Session ID: session_abcdef\nView: https://claude.ai/code/session_abcdef",
		"Session ID: session_abc\nView: https://claude.ai/code/session_abcdef?m=0",
		"Session ID: session_other\nThis is not session_abc",
		"session_abc",
	} {
		e.file("reply", "printf 'Sent to cloud session.\n"+reply+"\n'")
		if err := e.claude.FollowUp(context.Background(), testRun, "go"); err == nil {
			t.Errorf("the answer %q was taken for session_abc", reply)
		}
	}
}
