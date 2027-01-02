package main

import (
	"bufio"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// Each line reaches the reader before the command exits.
func TestDelegateWatchCmd_FlushesEachLineBeforeExit(t *testing.T) {
	mailWorker(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cmd := delegateWatchCmd()
	cmd.SetOut(w)
	exited := make(chan int, 1)
	go func() {
		c, err := runDelegateWatch(cmd, "w1", 1500*time.Millisecond)
		if err != nil {
			t.Errorf("watch: %v", err)
		}
		w.Close()
		exited <- c
	}()
	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	select {
	case first := <-lines:
		select {
		case <-exited:
			t.Fatal("command exited before the first line was read")
		default:
		}
		if !strings.Contains(first, "name=w1 state=") {
			t.Fatalf("first line %q", first)
		}
	case <-time.After(1200 * time.Millisecond):
		t.Fatal("no line before the command ended")
	}
	if c := <-exited; c != session.TimeoutExit {
		t.Fatalf("exit %d", c)
	}
	var last string
	for l := range lines {
		last = l
	}
	if last != session.WatchRerun {
		t.Fatalf("last line %q", last)
	}
}

func TestReviewWatchReportsPrintFailure(t *testing.T) {
	mailWorker(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	w.Close()
	for _, name := range []string{"w1", ""} {
		cmd := delegateWatchCmd()
		cmd.SetOut(w)
		if _, err := runDelegateWatch(cmd, name, 100*time.Millisecond); err == nil {
			t.Errorf("ignored output failure for watch %q", name)
		}
	}
}

func TestCloudWatchHelp(t *testing.T) {
	help := delegateWatchCmd().Long
	if !strings.Contains(help, "records final delivery receipts") || !strings.Contains(help, "6 for unknown") || !strings.HasSuffix(help, waitExitHelp) {
		t.Fatal(help)
	}
}
