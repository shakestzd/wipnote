package cloud

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

const trustPrompt = `printf ' Do you trust this folder?\n > No, exit\n   Yes, I trust this folder\n'
untilAnswered
created waited
`

func TestStart_StoresTheSessionAndClosesThePane(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc123")
	brief := "Fix `it` with $(touch pwned) \"quotes\", 'single' and $HOME.\n\nSecond line; exit 1"
	r := e.request()
	r.Brief = brief
	s, err := e.claude.Start(context.Background(), r)
	if err != nil || s.State != StateStarted {
		t.Fatalf("Start = %+v, %v", s, err)
	}
	if s.SessionID != "session_abc123" || s.URL != "https://claude.ai/code/session_abc123" {
		t.Fatalf("session = %q, url = %q", s.SessionID, s.URL)
	}
	if s.Branch != "main" || s.Commit != runGit(t, e.project, "rev-parse", "main") {
		t.Fatalf("base = %s at %s", s.Branch, s.Commit)
	}
	if stored, err := e.claude.Look(context.Background(), testRun); err != nil || stored != s {
		t.Fatalf("stored = %+v, %v; want %+v", stored, err, s)
	}
	if got := e.read("brief"); !strings.HasPrefix(got, brief+"\n") {
		t.Fatalf("claude got the brief %q", got)
	}
	if e.herdr.openPanes() != 0 {
		t.Fatal("the pane of a good start stays open")
	}
	run, _ := e.claude.Store.Run(testRun)
	if info, _ := run.Read(); info.Finished || info.Host != "herdr" || info.Start.IsZero() || info.Label == "" {
		t.Fatalf("run = %+v; a started session still runs", info)
	}
}

func TestStart_BriefStaysOutOfThePaneLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	e.mustStart(StateStarted)
	if screen := e.herdr.panes["w1:p2"].screen.String(); strings.Contains(screen, "flaky") {
		t.Fatalf("the brief is on the pane: %s", screen)
	}
}

func TestStart_TrustPromptWaitsAndASecondLookFindsTheSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t, trustPrompt)
	s := e.mustStart(StateWaiting)
	if s.Reason != ReasonPrompt || e.herdr.openPanes() != 1 {
		t.Fatalf("waiting: %+v, %d open panes", s, e.herdr.openPanes())
	}
	if again, err := e.claude.Look(context.Background(), testRun); err != nil || again.State != StateWaiting {
		t.Fatalf("Look before the answer = %+v, %v", again, err)
	}
	e.file("answered", "")
	if got := e.lookUntil(StateStarted); got.SessionID != "session_waited" || e.herdr.openPanes() != 0 {
		t.Fatalf("Look after the answer = %+v, %d open panes", got, e.herdr.openPanes())
	}
}

func (e env) lookUntil(want State) Session {
	e.t.Helper()
	var s Session
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var err error
		if s, err = e.claude.Look(context.Background(), testRun); err != nil {
			e.t.Fatal(err)
		}
		if s.State == want {
			return s
		}
	}
	e.t.Fatalf("Look stays at %+v, want %s", s, want)
	return s
}

func TestStart_SignInPromptWaits(t *testing.T) {
	t.Parallel()
	e := newEnv(t, `printf 'Select login method:\n 1. Claude account with subscription\n'; exec sleep 5`)
	if s := e.mustStart(StateWaiting); s.Reason != ReasonPrompt {
		t.Fatalf("reason = %s", s.Reason)
	}
}

func TestStart_FailuresKeepThePaneAndSayWhy(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		body string
		want Reason
	}{
		"branch error":  {"echo 'Error: token=hunter2hunter2 cannot find branch main'; exit 1", ReasonExitStatus},
		"empty output":  {"exit 0", ReasonNoSession},
		"torn output":   {"echo 'View: https://claude.ai/code/session_abc?from=cli'", ReasonNoSession},
		"created, bad":  {"created abc; exit 3", ReasonExitStatus},
		"other branch":  {"echo 'Branch main is not on GitHub, starting from dev'; created abc", ReasonOtherBranch},
		"shell failure": {"rm \"$here/start\"; kill -9 $$", ReasonExitStatus},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, tc.body)
			s := e.mustStart(StateFailed)
			if s.Reason != tc.want || !strings.Contains(s.Reason.String(), "still open") {
				t.Errorf("reason = %s, want %s", s.Reason, tc.want)
			}
			run, _ := e.claude.Store.Run(testRun)
			if record, _ := os.ReadFile(filepath.Join(run.Dir(), runstore.FileCloud)); strings.Contains(string(record), "hunter2") {
				t.Errorf("the record holds text from the screen: %s", record)
			}
			if info, _ := run.Read(); !info.Finished || e.herdr.openPanes() != 1 {
				t.Errorf("finished = %v, open panes = %d", info.Finished, e.herdr.openPanes())
			}
			if _, err := e.claude.FollowUp(context.Background(), testRun, "go on", cloudgate.Grant()); !errors.Is(err, ErrNotStarted) {
				t.Errorf("a follow-up to a failed start = %v", err)
			}
		})
	}
}

func TestStart_TimesOutAndALaterLookSettles(t *testing.T) {
	t.Parallel()
	e := newEnv(t, `echo "Uploading"; untilAnswered; created late`)
	e.claude.StartTimeout = time.Second
	s := e.mustStart(StateTimedOut)
	if s.Reason != ReasonNoAnswer || e.herdr.openPanes() != 1 {
		t.Fatalf("reason = %s, open panes = %d", s.Reason, e.herdr.openPanes())
	}
	if again, _ := e.claude.Look(context.Background(), testRun); again.State != StateTimedOut {
		t.Fatalf("Look while it still runs = %+v", again)
	}
	e.file("answered", "")
	if got := e.lookUntil(StateStarted); got.SessionID != "session_late" {
		t.Fatalf("session = %q", got.SessionID)
	}
}

func TestStart_ClosedPaneIsAFailure(t *testing.T) {
	t.Parallel()
	e := newEnv(t, trustPrompt)
	s := e.mustStart(StateWaiting)
	_ = e.herdr.Close(context.Background(), herdr.PaneID(s.Pane))
	if got := e.lookUntil(StateFailed); got.Reason != ReasonPaneClosed {
		t.Fatalf("reason = %s", got.Reason)
	}
}

func TestStart_HerdrRefusesTheLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	e.herdr.onRun = func() error { return errors.New("no") }
	if s, err := e.start(); err == nil || s.State != StateFailed || s.Reason != ReasonNotRun {
		t.Fatalf("Start = %+v, %v", s, err)
	}
	e.herdr.onRun = nil
	r := e.request()
	r.RunID = "dlg-aaaaaaaaaaaa"
	if s, err := e.claude.Start(context.Background(), r); err != nil || s.State != StateStarted {
		t.Fatalf("the clone stays taken: %+v, %v", s, err)
	}
}

// Claude Code reads the branch while it starts, so a start must see its own
// branch until it ends.
func TestStart_TwoAtOnceKeepTheirBranches(t *testing.T) {
	t.Parallel()
	e := newEnv(t, `sleep 0.2; created "$(git branch --show-current | tr -d -)at$(git rev-parse HEAD)"`)
	want := map[string]string{"topic-a": e.branch("topic-a"), "topic-b": e.branch("topic-b")}
	e.push("topic-a")
	e.push("topic-b")
	var wg sync.WaitGroup
	for branch, run := range map[string]string{"topic-a": "dlg-aaaaaaaaaaaa", "topic-b": "dlg-bbbbbbbbbbbb"} {
		wg.Go(func() {
			r := e.request()
			r.RunID, r.Branch = run, branch
			s, err := e.claude.Start(context.Background(), r)
			id := "session_" + strings.ReplaceAll(branch, "-", "") + "at" + want[branch]
			if err != nil || s.SessionID != id || s.Commit != want[branch] {
				t.Errorf("%s: %+v, %v; want %s", branch, s, err, id)
			}
		})
	}
	wg.Wait()
}

// A start that waits for the person still needs the branch it was given.
func TestStart_RefusesWhileAnotherWaits(t *testing.T) {
	t.Parallel()
	e := newEnv(t, trustPrompt)
	first := e.mustStart(StateWaiting)
	r := e.request()
	r.RunID = "dlg-bbbbbbbbbbbb"
	_, err := e.claude.Start(context.Background(), r)
	if !errors.Is(err, ErrCloneBusy) || !strings.Contains(err.Error(), testRun) || !strings.Contains(err.Error(), first.Pane) {
		t.Fatalf("second start = %v", err)
	}
	e.file("answered", "")
	e.lookUntil(StateStarted)
	if s, err := e.claude.Start(context.Background(), r); err != nil || s.State != StateWaiting && s.State != StateStarted {
		t.Fatalf("start after the first ended = %+v, %v", s, err)
	}
}

func TestStart_RefusalsWriteNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(e env, r *StartRequest)
		want   error
		text   string
	}{
		"unpushed":   {func(e env, _ *StartRequest) { e.commit("later.txt") }, ErrNotOnGitHub, "push -u origin 'main'"},
		"secret":     {func(_ env, r *StartRequest) { r.Brief = "one\ntwo\npassword=hunter2hunter2\n" }, ErrText, "line 3"},
		"home path":  {func(_ env, r *StartRequest) { r.Brief = "one\nsee " + os.Getenv("HOME") + "/notes.md\n" }, ErrText, "line 2"},
		"dash":       {func(_ env, r *StartRequest) { r.Brief = "--help" }, ErrText, "-"},
		"empty":      {func(_ env, r *StartRequest) { r.Brief = " \n" }, ErrText, "empty"},
		"session id": {func(_ env, r *StartRequest) { r.Brief = "session_abc\n" }, ErrText, "session"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, "created abc")
			r := e.request()
			tc.change(e, &r)
			_, err := e.claude.Start(context.Background(), r)
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.text) {
				t.Fatalf("Start = %v, want %v with %q", err, tc.want, tc.text)
			}
			if strings.Contains(err.Error(), "hunter2") || (name == "home path" && strings.Contains(err.Error(), os.Getenv("HOME"))) {
				t.Fatalf("the refusal shows the value: %v", err)
			}
			e.noRun()
		})
	}
}

func TestStart_WantsAKnownClaude(t *testing.T) {
	e, bin := newEnv(t, "created abc"), t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, version := range []string{"2.1.180 (Claude Code)", "?"} {
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho '"+version+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := e.start(); !errors.Is(err, ErrOldClaude) || !strings.Contains(err.Error(), "claude update") {
			t.Errorf("version %q gave %v", version, err)
		}
		e.noRun()
	}
}

// Two looks can overlap: the first reads the prompt, the second sees the
// session and closes the pane, and only then the first one saves.
func TestLook_AStaleLookKeepsTheSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t, trustPrompt)
	e.mustStart(StateWaiting)
	second := make(chan struct{})
	var began atomic.Bool
	e.herdr.onRead = func(herdr.PaneID) {
		if !began.CompareAndSwap(false, true) {
			return
		}
		e.file("answered", "")
		go func() {
			defer close(second)
			e.lookUntil(StateStarted)
		}()
		select { // only the run's lock holds the second look back
		case <-second:
		case <-time.After(500 * time.Millisecond):
		}
	}
	if _, err := e.claude.Look(context.Background(), testRun); err != nil {
		t.Fatal(err)
	}
	<-second
	if s, err := e.claude.Look(context.Background(), testRun); err != nil || s.SessionID != "session_waited" {
		t.Fatalf("the stored session is %+v, %v", s, err)
	}
}

func TestStart_PaneReusedBeforeTheLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	e.herdr.onSettled = func(id herdr.PaneID) { e.herdr.panes[id].reused = true }
	s, err := e.start()
	if err == nil || s.State != StateFailed || !strings.Contains(err.Error(), "someone-else") {
		t.Fatalf("Start = %+v, %v", s, err)
	}
	if screen := e.herdr.panes["w1:p2"].screen.String(); screen != "" {
		t.Fatalf("typed into another terminal: %q", screen)
	}
}

// A start whose caller gave up after the line was typed may still make a
// session, so it keeps the clone and a later look finds it.
func TestStart_CancelledWhileTheLineIsTyped(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	ctx, cancel := context.WithCancel(context.Background())
	e.herdr.afterRun = func() error { cancel(); return ctx.Err() }
	if s, err := e.claude.Start(ctx, e.request()); !errors.Is(err, context.Canceled) || s.State.ended() {
		t.Fatalf("Start = %+v, %v", s, err)
	}
	if s := e.lookUntil(StateStarted); s.SessionID != "session_abc" {
		t.Fatalf("session = %+v", s)
	}
}

// At these widths the warning about the branch and the marker lines break.
func TestStart_InANarrowPane(t *testing.T) {
	t.Parallel()
	for _, width := range []int{32, 40} {
		for body, want := range map[string]State{
			"created abc": StateStarted,
			"echo 'Branch main is not on GitHub, starting from dev'; created abc": StateFailed,
		} {
			t.Run(fmt.Sprintf("%d %s", width, want), func(t *testing.T) {
				t.Parallel()
				e := newEnv(t, body)
				e.herdr.width = width
				if s := e.mustStart(want); s.SessionID != "session_abc" {
					t.Fatalf("session = %+v", s)
				}
			})
		}
	}
}

// herdr gives the last lines only, and a narrow pane makes more of them. The
// warning at the top is then not seen, so this is no good start.
func TestStart_ALongOutputInANarrowPane(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "echo 'Branch main is not on GitHub, starting from dev'; seq 1000000001 1000000150 | sed 's/$/ files are sent to the cloud/'; created abc")
	e.herdr.width = 32
	if s := e.mustStart(StateFailed); s.Reason != ReasonOutputCut || e.herdr.openPanes() != 1 {
		t.Fatalf("Start = %+v, %d open panes", s, e.herdr.openPanes())
	}
}

// The pane of a good start can hold something the person started.
func TestStart_LeavesABusyPaneForALaterLook(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	e.herdr.onRead = func(id herdr.PaneID) { e.herdr.panes[id].person.Store(true) }
	s := e.mustStart(StateStarted)
	if s.SessionID != "session_abc" || s.Pane == "" || s.Reason != ReasonPaneOpen || e.herdr.openPanes() != 1 {
		t.Fatalf("Start = %+v, %d open panes", s, e.herdr.openPanes())
	}
	if _, err := e.claude.FollowUp(context.Background(), testRun, "go", cloudgate.Grant()); err != nil {
		t.Fatalf("a follow-up while the pane is open: %v", err)
	}
	e.herdr.panes["w1:p2"].person.Store(false)
	if got, err := e.claude.Look(context.Background(), testRun); err != nil || got.Pane != "" || got.Reason != "" || got.SessionID != s.SessionID || e.herdr.openPanes() != 0 {
		t.Fatalf("Look = %+v, %v", got, err)
	}
}

func TestStart_AFailedCloseIsNotAFailedStart(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "created abc")
	e.herdr.closeErr = errors.New("no")
	if s := e.mustStart(StateStarted); s.Reason != ReasonPaneOpen {
		t.Fatalf("Start = %+v", s)
	}
	outside := *e.claude
	outside.Herdr = nil
	if s, err := outside.Look(context.Background(), testRun); err != nil || s.State != StateStarted {
		t.Fatalf("a look from outside herdr = %+v, %v", s, err)
	}
	e.herdr.closeErr = nil
	if s, err := e.claude.Look(context.Background(), testRun); err != nil || s.Reason != "" || e.herdr.openPanes() != 0 {
		t.Fatalf("Look = %+v, %v", s, err)
	}
}

func TestStart_AnUnreadableRunKeepsTheClone(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(dir string) error{
		"torn record": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, runstore.FileCloud), []byte("{"), 0o600)
		},
		"no terminal": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, runstore.FileCloud), []byte(`{"state":"waiting","reason":"prompt","branch":"main","commit":"c0","pane":"w1:p2"}`), 0o600)
		},
		"no record": func(dir string) error { return os.Remove(filepath.Join(dir, runstore.FileCloud)) },
		"no run":    os.RemoveAll,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, trustPrompt)
			e.mustStart(StateWaiting)
			run, err := e.claude.Store.Run(testRun)
			if err != nil {
				t.Fatal(err)
			}
			if err := spoil(run.Dir()); err != nil {
				t.Fatal(err)
			}
			r := e.request()
			r.RunID = "dlg-bbbbbbbbbbbb"
			_, err = e.claude.Start(context.Background(), r)
			hold := filepath.Join(cloneFor(e.claude.Store.Root()).holders(), testRun)
			if !errors.Is(err, ErrCloneBusy) || !strings.Contains(err.Error(), testRun) || !strings.Contains(err.Error(), "remove "+hold) {
				t.Fatalf("second start = %v", err)
			}
			if err := os.Remove(hold); err != nil { // as the message says
				t.Fatal(err)
			}
			if s, err := e.claude.Start(context.Background(), r); err != nil || s.State != StateWaiting {
				t.Fatalf("start after the clone was freed = %+v, %v", s, err)
			}
		})
	}
}

func TestStart_AFinalStateFreesTheClone(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]State{"created abc": StateStarted, "exit 1": StateFailed, trustPrompt: StateWaiting} {
		t.Run(string(want), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, body)
			e.mustStart(want)
			_, err := os.Stat(filepath.Join(cloneFor(e.claude.Store.Root()).holders(), testRun))
			if held := err == nil; held == want.ended() {
				t.Fatalf("held = %v after %s", held, want)
			}
		})
	}
}
