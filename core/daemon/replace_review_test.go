package daemon

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
)

// Review findings on the replacement (bug-a033f695).

// startForceKillableDaemon is startOlderDaemon whose stop is a SIGKILL: the
// listener goes away and its lease file stays, heartbeat still fresh.
func startForceKillableDaemon(t *testing.T, root, v string) func() {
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
	kill := func() { once.Do(func() { cancel(); _ = ln.Close() }) }
	t.Cleanup(kill)
	return kill
}

// A force-killed older daemon leaves a fresh lease behind. The replacement
// releases it and starts its own writer instead of waiting on a dead owner.
func TestEnsureDaemon_ReplacesForceKilledOlderDaemon(t *testing.T) {
	root := newHerdRoot(t)
	kill := startForceKillableDaemon(t, root, "0.97.0")
	exe := asTestChildWriter(t, root)
	stopChildWriter(t, root)
	stopper := &fakeStopper{stop: kill}

	res, err := EnsureDaemonWith(ensureCtx(t), root, exe, os.Getpid(),
		EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn})
	if err != nil {
		t.Fatalf("ensure after a force-kill: %v", err)
	}
	if res.Replaced == nil || res.Socket != SocketPath(root) {
		t.Fatalf("result = %+v, want a replacement on the project socket", res)
	}
	ping, err := NewReadClient(root).Ping(ensureCtx(t))
	if err != nil || ping.PID == os.Getpid() || ping.AttachedPIDs != 1 {
		t.Fatalf("ping = %+v, %v; want the new writer with this launcher attached", ping, err)
	}
}

// The release removes only the stopped owner's lease, never a successor's.
func TestReleaseStoppedOwner_OnlyThatToken(t *testing.T) {
	root := newHerdRoot(t)
	writeRecordForTest(t, root, func(r *LeaseRecord) { r.Token = "successor" })
	if err := releaseStoppedOwner(root, "stopped"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if rec := InspectLease(root).Record; rec == nil || rec.Token != "successor" {
		t.Fatalf("lease = %+v, want the successor's lease kept", rec)
	}
	if err := releaseStoppedOwner(root, "successor"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := os.Stat(LeasePath(root)); !os.IsNotExist(err) {
		t.Fatalf("lease file stat err = %v, want it removed", err)
	}
	if err := releaseStoppedOwner(root, "successor"); err != nil {
		t.Fatalf("release of a missing lease: %v", err)
	}
}

// OnReplace runs before the stop, so a launcher can extend its wait; it does
// not run when the replacement is aborted.
func TestReplaceOlder_OnReplaceBeforeStopOnly(t *testing.T) {
	root := newHerdRoot(t)
	startOlderDaemon(t, root, "0.97.0")
	client := NewReadClient(root)
	old := InspectLease(root).Record

	var order []string
	stopper := &fakeStopper{stop: func() { order = append(order, "stop") }}
	opts := EnsureOptions{SelfVersion: "0.100.0", StopOlder: stopper.fn,
		OnReplace: func() { order = append(order, "replace") }}
	if !tryReplaceOlder(ensureCtx(t), client, root, old, opts) {
		t.Fatal("replacement aborted, want it to proceed")
	}
	if len(order) != 2 || order[0] != "replace" || order[1] != "stop" {
		t.Fatalf("order = %v, want [replace stop]", order)
	}

	root2 := newHerdRoot(t)
	startOlderDaemon(t, root2, "0.97.0")
	client2 := NewReadClient(root2)
	if _, err := client2.Attach(ensureCtx(t), os.Getpid()); err != nil {
		t.Fatalf("attach: %v", err)
	}
	called := false
	opts.OnReplace = func() { called = true }
	if tryReplaceOlder(ensureCtx(t), client2, root2, InspectLease(root2).Record, opts) || called {
		t.Fatalf("held daemon: OnReplace called=%v, want an abort with no call", called)
	}
}

// A launcher that attached to the older daemon after the replacing
// launcher's last ping is held by the new daemon within one interval.
func TestKeepAttached_ReattachesToReplacement(t *testing.T) {
	root := newHerdRoot(t)
	sock := SocketPath(root)
	serve := func() func() {
		ln, err := NewListener(ListenerConfig{SocketPath: sock})
		if err != nil {
			t.Fatalf("new listener: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { _ = ln.Serve(ctx) }()
		waitForSocket(t, sock)
		return func() { cancel(); _ = ln.Close(); _ = os.Remove(sock) }
	}
	stopOld := serve()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go KeepAttached(ctx, root, os.Getpid(), 20*time.Millisecond)
	waitAttached(t, root, 1)

	stopOld()
	stopNew := serve()
	defer stopNew()
	waitAttached(t, root, 1)
}

func waitAttached(t *testing.T, root string, want int) {
	t.Helper()
	client := NewReadClient(root)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ping, err := client.Ping(context.Background()); err == nil && ping.AttachedPIDs == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("daemon never reported %d attached launcher(s)", want)
}
