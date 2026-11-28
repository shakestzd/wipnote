package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/daemon"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/observe/otel/collector"
)

// Tests for a launch that finds a wipnote process from before the move still
// running (feat-b153fe64; PR 390 review, suspicion 9).

func writeWriterLease(t *testing.T, code string, heartbeat time.Time) {
	t.Helper()
	data, err := json.Marshal(daemon.LeaseRecord{Format: 2, Token: "test-token", PID: os.Getpid(), StartedAt: heartbeat, HeartbeatAt: heartbeat})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(daemon.LeasePath(code), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeSessionCollectorPID records pid as the collector of a session in the
// old store folder, as a launcher's watchdog does.
func writeSessionCollectorPID(t *testing.T, code string, pid int) {
	t.Helper()
	collector.WriteSharedSessionPID(code, "sess-1", pid, 1, collector.SessionExport{})
}

// A writer daemon whose lease in the old folder has a fresh heartbeat keeps the
// folder and the index. The app store still takes a record it lacks. A launch
// after the heartbeat went stale removes the folder.
func TestAutoMoveStore_FreshWriterLeaseKeepsTheOldFolder(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	var out bytes.Buffer
	autoMoveStore(&out, false)
	head := extGit(t, p.code, "rev-parse", "HEAD")
	writeWriterLease(t, p.code, time.Now())
	late := filepath.Join("features", "feat-44444444.html")
	if err := os.WriteFile(filepath.Join(p.code, ".wipnote", late), []byte(featureRecord("feat-44444444", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	autoMoveStore(&out, true)
	if !strings.Contains(out.String(), "a writer daemon (pid") {
		t.Errorf("the launch does not name the writer daemon:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); err != nil {
		t.Errorf("the launch removed the old folder under a running writer daemon: %v", err)
	}
	if now := extGit(t, p.code, "rev-parse", "HEAD"); now != head {
		t.Errorf("the launch committed in the project under a running writer daemon: %s", extGit(t, p.code, "log", "-1", "--format=%s"))
	}
	root := paths.ShadowRootFor(p.code)
	if _, err := os.Stat(filepath.Join(root, ".wipnote", late)); err != nil {
		t.Errorf("the record written after the copy is not in the app store: %v", err)
	}
	if cliOut, err := runCLI(t, "store", "move", "--untrack"); err == nil || !strings.Contains(err.Error()+cliOut, "a writer daemon (pid") {
		t.Errorf("`store move --untrack` did not stop at the writer daemon: %v\n%s", err, cliOut)
	}
	if cliOut, err := runCLI(t, "store", "move", "--untrack", "--dry-run"); err != nil || !strings.Contains(cliOut, "would stop at") {
		t.Errorf("the dry run does not name the stop: %v\n%s", err, cliOut)
	}

	writeWriterLease(t, p.code, time.Now().Add(-10*time.Minute))
	out.Reset()
	autoMoveStore(&out, true)
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Errorf("the old folder is still there after the writer's heartbeat went stale:\n%s", out.String())
	}
	if tracked := extGit(t, p.code, "ls-files", ".wipnote"); tracked != "" {
		t.Errorf("the project still tracks store files:\n%s", tracked)
	}
}

// A session's collector pid file that names a running process keeps the old
// folder. A file that names a process that has exited does not. The shared
// lease itself leaves with the store, so it is no sign of an old process.
func TestAutoMoveStore_LiveCollectorRecordKeepsTheOldFolder(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	writeSessionCollectorPID(t, p.code, os.Getpid())
	var out bytes.Buffer
	autoMoveStore(&out, true)
	if !strings.Contains(out.String(), "a telemetry collector (pid") {
		t.Errorf("the launch does not name the collector:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "config.json")); err != nil {
		t.Errorf("the launch removed the old folder under a running collector: %v", err)
	}
	if tracked := extGit(t, p.code, "ls-files", ".wipnote"); tracked == "" {
		t.Error("the launch untracked the store under a running collector")
	}

	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	writeSessionCollectorPID(t, p.code, gone.Process.Pid)
	out.Reset()
	autoMoveStore(&out, true)
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Errorf("the old folder is still there after the collector exited:\n%s", out.String())
	}
}

// A process that holds a file of the old folder open for append across a
// launch loses no line, as long as a session's collector pid file names it. The app store's
// copy takes each tail, and no rescue copy is made.
func TestAutoMoveStore_OpenAppendFileLosesNoLine(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	rel := filepath.Join("sessions", "sess-1", "events.ndjson")
	file := filepath.Join(p.code, ".wipnote", rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	log, stop := filepath.Join(p.base, "written.log"), filepath.Join(p.base, "stop")
	script := `exec 3>>"$FILE"; i=0; while [ ! -f "$STOP" ]; do i=$((i+1)); echo "line-$i" >&3 && echo "line-$i" >> "$LOG"; sleep 0.005; done`
	w := exec.Command("sh", "-c", script)
	w.Env = append(os.Environ(), "FILE="+file, "LOG="+log, "STOP="+stop)
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Process.Kill() })
	writeSessionCollectorPID(t, p.code, w.Process.Pid)
	time.Sleep(100 * time.Millisecond)
	var out bytes.Buffer
	autoMoveStore(&out, false) // an ordinary command copies the store
	time.Sleep(150 * time.Millisecond)
	autoMoveStore(&out, true) // a launch while the process runs
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the launch removed the file a running process appends to: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := os.WriteFile(stop, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = w.Wait()
	autoMoveStore(&out, true) // a later launch, with the process gone
	root := paths.ShadowRootFor(p.code)
	wrote := strings.Fields(mustRead(t, log))
	if len(wrote) < 10 {
		t.Fatalf("setup: the process wrote only %d lines", len(wrote))
	}
	if got := strings.Fields(mustRead(t, filepath.Join(root, ".wipnote", rel))); strings.Join(got, " ") != strings.Join(wrote, " ") {
		t.Errorf("the app store's copy has %d lines, the process wrote %d\n%s", len(got), len(wrote), out.String())
	}
	if rescued, _ := filepath.Glob(filepath.Join(root, storeRescueDir, "*", "*", rel)); len(rescued) > 0 {
		t.Errorf("the grown file went to the rescue folder %d time(s)", len(rescued))
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Errorf("the old folder is still there after the process exited:\n%s", out.String())
	}
}

// copyOrCompare appends only when the app store's copy is a non-empty start of
// the old file.
func TestCopyOrCompare_AppendsOnlyToAPrefix(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, old, store, want string
		state                  storeFileState
	}{
		{"prefix", "a\nb\nc\n", "a\n", "a\nb\nc\n", storeFileGrown},
		{"same", "a\n", "a\n", "a\n", storeFileSame},
		{"other", "a\nb\n", "x\n", "x\n", storeFileDiffers},
		{"store is longer", "a\n", "a\nb\n", "a\nb\n", storeFileDiffers},
		{"empty store copy", "a\n", "", "", storeFileDiffers},
	}
	for _, c := range cases {
		from, to := filepath.Join(dir, c.name+"-old"), filepath.Join(dir, c.name+"-store")
		if err := os.WriteFile(from, []byte(c.old), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte(c.store), 0o644); err != nil {
			t.Fatal(err)
		}
		state, err := copyOrCompare(from, to)
		if err != nil || state != c.state {
			t.Errorf("%s: state %d, error %v, want state %d", c.name, state, err, c.state)
		}
		if got := mustRead(t, to); got != c.want {
			t.Errorf("%s: the app store's copy is %q, want %q", c.name, got, c.want)
		}
	}
}
