package daemon

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// startOlderDaemon serves an in-process listener on root and writes a fresh
// heartbeat lease that names this process at version v. The returned stop
// closes the listener and drops the lease, as a writer does on SIGTERM.
func startOlderDaemon(t *testing.T, root, v string) func() {
	t.Helper()
	ln, err := NewListener(ListenerConfig{SocketPath: SocketPath(root)})
	if err != nil {
		t.Fatalf("new listener: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = ln.Serve(ctx) }()
	waitForSocket(t, SocketPath(root))
	writeRecordForTest(t, root, func(r *LeaseRecord) { r.PID = os.Getpid(); r.Version = v })
	var once sync.Once
	stop := func() {
		once.Do(func() { cancel(); _ = ln.Close(); _ = os.Remove(LeasePath(root)) })
	}
	t.Cleanup(stop)
	return stop
}

// fakeStopper records the pids it was asked to stop. With err set it refuses.
type fakeStopper struct {
	mu    sync.Mutex
	calls []int
	err   error
	stop  func()
}

func (f *fakeStopper) fn(_ context.Context, _ string, pid int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, pid)
	if f.err != nil {
		return f.err
	}
	if f.stop != nil {
		f.stop()
	}
	return nil
}

func (f *fakeStopper) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// asTestChildWriter makes a spawned writer re-execute this test binary as a
// minimal writer server for root, so a replacement can start for real.
func asTestChildWriter(t *testing.T, root string) string {
	t.Helper()
	t.Setenv("WIPNOTE_NO_AUTO_WRITER", "")
	t.Setenv(childModeEnv, "serve")
	t.Setenv(childRootEnv, root)
	t.Setenv(childIdleEnv, "30s")
	if err := os.WriteFile(barrierPath(root), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return os.Args[0]
}

// stopChildWriter stops the test's own child writer that owns root's lease.
func stopChildWriter(t *testing.T, root string) {
	t.Helper()
	t.Cleanup(func() {
		pid := leaseOwnerPIDForTest(root)
		if pid <= 0 || pid == os.Getpid() {
			return
		}
		_ = syscall.Kill(pid, syscall.SIGTERM) // the test's own child, never a real daemon
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && !pidGone(pid) {
			time.Sleep(10 * time.Millisecond)
		}
	})
}

func ensureCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// An older heartbeat daemon that no launcher holds is stopped, and this
// version's writer starts and takes the attach.
func TestEnsureDaemon_ReplacesOlderDaemonWithNoAttached(t *testing.T) {
	root := newHerdRoot(t)
	stopOld := startOlderDaemon(t, root, "0.97.0")
	exe := asTestChildWriter(t, root)
	stopChildWriter(t, root)
	stopper := &fakeStopper{stop: stopOld}

	res, err := EnsureDaemonWith(ensureCtx(t), root, exe, os.Getpid(),
		EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn})
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if stopper.count() != 1 || stopper.calls[0] != os.Getpid() {
		t.Fatalf("stopper calls = %v, want one call for the lease pid %d", stopper.calls, os.Getpid())
	}
	if res.Replaced == nil || res.Replaced.Version != "0.97.0" {
		t.Fatalf("Replaced = %+v, want the 0.97.0 record", res.Replaced)
	}
	if res.Socket != SocketPath(root) || res.OlderHeldBy != 0 {
		t.Fatalf("result = %+v, want the project socket and no holders", res)
	}
	ping, err := NewReadClient(root).Ping(ensureCtx(t))
	if err != nil || ping.PID == os.Getpid() || ping.AttachedPIDs != 1 {
		t.Fatalf("ping = %+v, %v; want the new writer with this launcher attached", ping, err)
	}
}

// An older daemon that another launcher holds is left running, and the
// result names how many sessions hold it.
func TestEnsureDaemon_LeavesOlderDaemonWithAttached(t *testing.T) {
	root := newHerdRoot(t)
	startOlderDaemon(t, root, "0.97.0")
	if _, err := NewReadClient(root).Attach(ensureCtx(t), os.Getpid()); err != nil {
		t.Fatalf("attach: %v", err)
	}
	stopper := &fakeStopper{}

	res, err := EnsureDaemonWith(ensureCtx(t), root, "/nonexistent/wipnote", os.Getpid(),
		EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn})
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if stopper.count() != 0 {
		t.Fatalf("stopper called %d times, want none while a launcher holds the daemon", stopper.count())
	}
	if res.Replaced != nil || res.OlderHeldBy != 1 || res.Socket != SocketPath(root) {
		t.Fatalf("result = %+v, want left running, held by 1, attached", res)
	}
}

// A daemon of the same version, or one whose version does not parse, is
// never replaced.
func TestEnsureDaemon_LeavesEqualOrUnparsedVersion(t *testing.T) {
	for _, v := range []string{"0.100.0", "dev", ""} {
		t.Run("version="+v, func(t *testing.T) {
			root := newHerdRoot(t)
			startOlderDaemon(t, root, v)
			stopper := &fakeStopper{}
			res, err := EnsureDaemonWith(ensureCtx(t), root, "/nonexistent/wipnote", os.Getpid(),
				EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn})
			if err != nil {
				t.Fatalf("ensure: %v", err)
			}
			if stopper.count() != 0 || res.Replaced != nil || res.Socket != SocketPath(root) {
				t.Fatalf("stopper calls %d, result %+v; want no replacement", stopper.count(), res)
			}
		})
	}
}

// A stopper that refuses (the pid is not ours) keeps today's behaviour: the
// launcher attaches to the older daemon, which still serves.
func TestEnsureDaemon_StopRefusedAttachesToOlder(t *testing.T) {
	root := newHerdRoot(t)
	startOlderDaemon(t, root, "0.97.0")
	stopper := &fakeStopper{err: errors.New("process is no longer ours")}

	res, err := EnsureDaemonWith(ensureCtx(t), root, "/nonexistent/wipnote", os.Getpid(),
		EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn})
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if stopper.count() != 1 || res.Replaced != nil || res.Socket != SocketPath(root) {
		t.Fatalf("stopper calls %d, result %+v; want one refused stop and an attach", stopper.count(), res)
	}
	if ping, err := NewReadClient(root).Ping(ensureCtx(t)); err != nil || ping.PID != os.Getpid() {
		t.Fatalf("ping = %+v, %v; want the older daemon still serving", ping, err)
	}
}

// A launcher that attached between the first ping and the stop aborts the
// replacement: the re-check ping sees it.
func TestReplaceOlder_AbortsWhenAttachedSinceFirstPing(t *testing.T) {
	root := newHerdRoot(t)
	startOlderDaemon(t, root, "0.97.0")
	client := NewReadClient(root)
	if _, err := client.Attach(ensureCtx(t), os.Getpid()); err != nil {
		t.Fatalf("attach: %v", err)
	}
	old := InspectLease(root).Record
	stopper := &fakeStopper{}
	replaced := tryReplaceOlder(ensureCtx(t), client, root, old,
		EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn})
	if replaced || stopper.count() != 0 {
		t.Fatalf("replaced=%v stopper calls=%d; want abort before any stop", replaced, stopper.count())
	}
}

// olderOwner picks only a heartbeat-format owner of an older version that is
// the daemon which answered the ping, on this host.
func TestOlderOwner_Decision(t *testing.T) {
	host, _ := os.Hostname()
	rec := func(v string, pid int, h string) *LeaseRecord {
		return &LeaseRecord{Format: 2, Version: v, PID: pid, Hostname: h, Token: "t", HeartbeatAt: time.Now()}
	}
	held := func(r *LeaseRecord) LeaseState { return LeaseState{Status: LeaseHeld, Record: r} }
	ping := PingResult{PID: 4242}
	cases := []struct {
		name  string
		state LeaseState
		want  bool
	}{
		{"older heartbeat owner", held(rec("0.97.0", 4242, host)), true},
		{"equal version", held(rec("0.100.0", 4242, host)), false},
		{"newer version", held(rec("0.101.0", 4242, host)), false},
		{"unparsed version", held(rec("dev", 4242, host)), false},
		{"lease names another pid", held(rec("0.97.0", 7, host)), false},
		{"lease from another host", held(rec("0.97.0", 4242, host+"-other")), false},
		{"held but unparsed record", LeaseState{Status: LeaseHeld}, false},
		{"legacy owner", LeaseState{Status: LeaseLegacyHeld, LegacyPID: 4242}, false},
		{"free", LeaseState{Status: LeaseFree}, false},
	}
	for _, c := range cases {
		if got := olderOwner(c.state, ping, "0.100.0") != nil; got != c.want {
			t.Errorf("%s: olderOwner != nil is %v, want %v", c.name, got, c.want)
		}
	}
}

// After a replacement the notice says so in one line and never promises an
// idle exit.
func TestOlderOwnerNotice_Replaced(t *testing.T) {
	root := t.TempDir()
	old := &LeaseRecord{Version: "0.97.0", PID: 42}
	n := OlderOwnerNotice(root, "0.100.0", EnsureResult{Replaced: old})
	if !strings.Contains(n, "replaced") || !strings.Contains(n, "0.97.0") || strings.Contains(n, "\n") {
		t.Fatalf("notice = %q, want one line saying 0.97.0 was replaced", n)
	}
}

// An older daemon left running names how many sessions hold it.
func TestOlderOwnerNotice_HeldNamesCount(t *testing.T) {
	root := t.TempDir()
	writeRecordForTest(t, root, func(r *LeaseRecord) { r.Version = "0.97.0" })
	for held, want := range map[int]string{1: "1 session uses it", 3: "3 sessions use it"} {
		n := OlderOwnerNotice(root, "0.100.0", EnsureResult{OlderHeldBy: held})
		if !strings.Contains(n, want) || strings.Contains(n, "idles out") {
			t.Errorf("held by %d: notice = %q, want %q and no idle-out promise", held, n, want)
		}
	}
}
