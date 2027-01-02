package cloud

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

func TestFollowUp_ReachesTheStoredSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc123")
	e.mustStart(StateStarted)
	message := "Now $(rm x) 'run' the tests"
	if s, err := e.claude.FollowUp(context.Background(), testRun, message, cloudgate.Grant()); err != nil || s.Pending != "" {
		t.Fatal(s, err)
	}
	if e.read("message") != message+reportInstruction(testRun, 2) || e.read("target") != "session_abc123" {
		t.Fatalf("claude got %q for %q", e.read("message"), e.read("target"))
	}
}

func TestFollowUp_ReportsWhatWentWrong(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc123")
	e.mustStart(StateStarted)
	send := func(m string) (Reason, error) {
		s, err := e.claude.FollowUp(context.Background(), testRun, m, cloudgate.Grant())
		return s.Pending, err
	}
	for reply, want := range map[string]Reason{"echo 'Error: Session not found'; exit 1": ReasonSendExit, "echo hello": ReasonSendUnconfirmed} {
		e.file("reply", reply)
		if got, err := send("go"); err != nil || got != want {
			t.Errorf("the answer %q = %q, %v, want %q", reply, got, err, want)
		}
	}
	if _, err := send("token=hunter2hunter2"); !errors.Is(err, ErrText) {
		t.Errorf("a secret = %v", err)
	}
	e.file("reply", "exec sleep 30")
	e.claude.SendTimeout = 200 * time.Millisecond
	began := time.Now()
	if got, err := send("go"); err != nil || got != ReasonSendCut || time.Since(began) > 10*time.Second {
		t.Errorf("a stuck send = %q, %v after %s", got, err, time.Since(began))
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
		if s, err := e.claude.FollowUp(context.Background(), testRun, "go", cloudgate.Grant()); err != nil || s.Pending != ReasonSendUnconfirmed {
			t.Errorf("the answer %q was taken for session_abc", reply)
		}
	}
}
