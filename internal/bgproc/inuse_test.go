package bgproc

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/daemon"
	"github.com/shakestzd/wipnote/internal/procsweep"
	"github.com/shakestzd/wipnote/observe/otel/collector"
)

const fakePID = 4000001 // above any pid the kernel gives out by default

func optsListing(command string) Options {
	opts := testOpts()
	opts.Lister = fakeTable(func() []procsweep.RawProc {
		return []procsweep.RawProc{{PID: fakePID, PPID: 1, Command: command}}
	})
	return opts
}

// staleHeartbeat is old enough that only the pid can show a live writer.
func staleHeartbeat() time.Time { return time.Now().Add(-time.Hour) }

// A writer in a container has no such pid on the host, or another process has it.
func TestInUse_AFreshHeartbeatNeedsNoPID(t *testing.T) {
	for name, opts := range map[string]Options{
		"no such pid":     {Lister: fakeTable(func() []procsweep.RawProc { return nil })},
		"another process": optsListing("vim notes.txt"),
	} {
		t.Run(name, func(t *testing.T) {
			root := mkProject(t)
			writeLease(t, root, fakePID, time.Now())
			live, err := InUse(context.Background(), root, opts)
			if err != nil || len(live) != 1 || live[0].PID != fakePID {
				t.Fatalf("live = %+v, err = %v", live, err)
			}
		})
	}
}

// A writer from before the heartbeat lease is named by writer.pid alone.
func TestInUse_FindsALegacyWriter(t *testing.T) {
	root := mkProject(t)
	child := startChild(t, "sleep", nil, "_serve-child", "--project-dir", root)
	pid := child.Process.Pid
	if err := os.WriteFile(daemon.LegacyLeasePath(root), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	live, err := InUse(context.Background(), root, testOpts())
	if err != nil || len(live) != 1 || live[0].PID != pid {
		t.Fatalf("live = %+v, err = %v, want pid %d", live, err, pid)
	}
}

// The lease reader names a live pid it could not identify. The pid is live but
// may be absent from the process table, or listed there without a command.
func TestInUse_KeepsALegacyPIDWithAnUnreadableCommandLine(t *testing.T) {
	child := startChild(t, "sleep", nil, "x")
	pid := child.Process.Pid
	saved := inspectLease
	t.Cleanup(func() { inspectLease = saved })
	inspectLease = func(string) daemon.LeaseState {
		return daemon.LeaseState{Status: daemon.LeaseFree, LegacyPID: pid}
	}
	for name, table := range map[string][]procsweep.RawProc{
		"not listed": nil,
		"no command": {{PID: pid, PPID: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			opts := Options{Lister: fakeTable(func() []procsweep.RawProc { return table })}
			live, err := InUse(context.Background(), mkProject(t), opts)
			if err != nil || len(live) != 1 || live[0].PID != pid {
				t.Fatalf("live = %+v, err = %v, want pid %d", live, err, pid)
			}
		})
	}
}

func TestInUse_DecidesByTheCommandLine(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		want    int
	}{
		"writer by another path": {"wipnote --project-dir /alias/repo _serve-child --headless", 1},
		"unreadable":             {"", 1},
		"reused pid":             {"vim notes.txt", 0},
	} {
		t.Run(name, func(t *testing.T) {
			root := mkProject(t)
			writeLease(t, root, fakePID, staleHeartbeat())
			live, err := InUse(context.Background(), root, optsListing(tc.command))
			if err != nil || len(live) != tc.want {
				t.Fatalf("live = %+v, err = %v, want %d", live, err, tc.want)
			}
		})
	}
}

func TestInUse_StalePIDIsNotInUse(t *testing.T) {
	root := mkProject(t)
	child := startChild(t, "sleep", nil, "x")
	_ = child.Process.Kill()
	waitGone(t, child.Process.Pid)
	writeLease(t, root, child.Process.Pid, staleHeartbeat())
	if live, err := InUse(context.Background(), root, optsListing("x")); err != nil || len(live) != 0 {
		t.Fatalf("live = %+v, err = %v", live, err)
	}
}

// A path is not a pattern: brackets in it are ordinary characters.
func TestInspectAndInUse_FindACollectorUnderABracketedPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project[1]")
	if err := os.MkdirAll(filepath.Join(root, ".wipnote", "sessions", "s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	collector.WriteCollectorPID(root, "s1", fakePID)
	opts := optsListing("wipnote otel-collect --session-id s1 --project-dir " + root + " --listen 127.0.0.1:0")
	live, err := InUse(context.Background(), root, opts)
	if err != nil || len(live) != 1 {
		t.Fatalf("InUse = %+v, err = %v", live, err)
	}
	procs, err := Inspect(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	find(t, procs, fakePID)
}

// A file that cannot be read may name a live process.
func TestInUse_AFileItCannotReadIsAnError(t *testing.T) {
	for name, file := range map[string]func(root string) string{
		"writer lease":     daemon.LeasePath,
		"legacy writer":    daemon.LegacyLeasePath,
		"shared collector": collector.SharedLeasePath,
		"session":          func(root string) string { return filepath.Join(root, ".wipnote", "sessions", "s1", ".collector-pid") },
	} {
		t.Run(name, func(t *testing.T) {
			root := mkProject(t)
			// A folder in the file's place fails to read for every user, root included.
			if err := os.MkdirAll(file(root), 0o755); err != nil {
				t.Fatal(err)
			}
			if live, err := InUse(context.Background(), root, optsListing("x")); err == nil {
				t.Fatalf("no error; live = %+v", live)
			}
			if _, err := Inspect(context.Background(), root, optsListing("x")); err != nil {
				t.Fatalf("the doctor's report failed: %v", err)
			}
		})
	}
}
