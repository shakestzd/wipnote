package cloud

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

// slowGitOnPath makes one git command sleep for as long as the returned file exists.
func slowGitOnPath(t *testing.T, command string) (reached string) {
	t.Helper()
	dir := t.TempDir()
	reached = filepath.Join(dir, "reached")
	writeTestFile(t, filepath.Join(dir, "git"), `#!/bin/sh
case " $* " in *" `+command+` "*) : >"`+reached+`"; sleep 20 ;; esac
PATH="${PATH#*:}"; exec git "$@"`)
	if err := os.Chmod(filepath.Join(dir, "git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return reached
}

func awaitFile(t *testing.T, path string) {
	t.Helper()
	for range 500 {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %s", path)
}

func TestGather_LeavesTheRecordFreeAndStopsWhenAsked(t *testing.T) {
	e := newEnv(t, "created abc")
	s := e.mustStart(StateStarted)
	run, err := e.claude.Store.Run(testRun)
	if err != nil {
		t.Fatal(err)
	}
	reached := slowGitOnPath(t, "fetch")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := Gather(ctx, e.claude.Store, testRun, false)
		done <- err
	}()
	awaitFile(t, reached)
	began := time.Now()
	if now, err := update(run, func(s Session) (Session, error) { return s, nil }); err != nil || now != s {
		t.Errorf("record = %+v, %v", now, err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled collection = %v", err)
	}
	if d := time.Since(began); d > 5*time.Second {
		t.Errorf("the record and the cancel took %s", d)
	}
}

func TestGit_ACallHasAShortLimit(t *testing.T) {
	e := newEnv(t, "created abc")
	e.mustStart(StateStarted)
	slowGitOnPath(t, "ls-remote")
	old := gitTimeout
	gitTimeout = time.Second
	defer func() { gitTimeout = old }()
	began := time.Now()
	if _, _, err := Gather(context.Background(), e.claude.Store, testRun, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("collection = %v", err)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Errorf("it took %s", d)
	}
	if old > time.Minute {
		t.Errorf("one call may take %s", old)
	}
}

// list must not wait for a message that goes out.
func TestFollowUp_LeavesTheRecordFree(t *testing.T) {
	e := newEnv(t, "created abc")
	e.mustStart(StateStarted)
	e.file("reply", "sleep 2; printf 'Sent to cloud session.\nSession ID: session_abc\n'")
	done := make(chan error, 1)
	go func() {
		_, err := e.claude.FollowUp(context.Background(), testRun, "go", cloudgate.Grant())
		done <- err
	}()
	time.Sleep(700 * time.Millisecond)
	began := time.Now()
	if _, err := e.claude.Look(context.Background(), testRun); err != nil || time.Since(began) > time.Second {
		t.Errorf("a look during a send = %v after %s", err, time.Since(began))
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestReleaseDead_OnlyAKilledCommandOfThisComputer(t *testing.T) {
	for name, c := range map[string]struct {
		owner string
		open  bool
	}{
		"killed":           {`{"process":"1999999999@1","host":"HOST","one_shot":true}`, false},
		"another host":     {`{"process":"1999999999@1","host":"elsewhere","one_shot":true}`, true},
		"not a one-shot":   {`{"process":"1999999999@1","host":"HOST"}`, true},
		"nothing is known": {"", true},
	} {
		svc, _ := newService(t, newEnv(t, ""))
		host, err := os.Hostname()
		if err != nil {
			t.Fatal(err)
		}
		if c.owner != "" {
			if err := os.MkdirAll(filepath.Dir(svc.ownerFile(testRun)), 0o700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, svc.ownerFile(testRun), strings.Replace(c.owner, "HOST", host, 1))
		}
		svc.releaseAllDead()
		if svc.open(t) != c.open {
			t.Errorf("%s: open = %v", name, svc.open(t))
		}
	}
	svc, _ := newService(t, newEnv(t, ""))
	if err := svc.own(testRun, true); err != nil {
		t.Fatal(err)
	}
	if svc.releaseAllDead(); !svc.open(t) {
		t.Error("a run whose command lives was released")
	}
}

// A probe that cannot start says nothing about the environment.
func TestProbe_AStartThatFailsKeepsTheProof(t *testing.T) {
	svc, _ := newService(t, newEnv(t, ""))
	svc.Adapter = func(string) Adapter { return slowAdapter{} } // its Start fails
	if _, _, err := svc.Probe(context.Background(), "codex", t.TempDir(), "main"); err == nil {
		t.Fatal("no error")
	}
	if _, err := svc.provedEnvironment("codex"); err != nil {
		t.Errorf("the proof is lost: %v", err)
	}
}

// A start that is killed has a slot and no session.
func TestLook_AStartThatWasKilled(t *testing.T) {
	svc, row := newService(t, newEnv(t, "")) // a run folder without a record
	if res, settled := svc.Look(context.Background(), row, false); !settled || res.Outcome != "gone" {
		t.Errorf("Look = %+v, %v", res, settled)
	}
	if err := svc.own(testRun, false); err != nil {
		t.Fatal(err)
	}
	if res, settled := svc.Look(context.Background(), delegationledger.Record{ID: testRun, Harness: "codex"}, false); settled {
		t.Errorf("a start that goes on = %+v", res)
	}
}
