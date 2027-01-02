package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

func TestLoadForceRun(t *testing.T) {
	dir := delegateRunProject(t)
	fakeLoad(t, session.MachineLoad{PerCore: 8}, nil)
	_, err := execDelegate(t, "run", "--force-load", "--", "codex", "exec", "-o", "own.md", "x")
	if err != nil {
		t.Fatal(err)
	}
	onlyRow(t, dir)
}

func TestLoadForceSpawn(t *testing.T) {
	delegateSessionProject(t)
	fakeLoad(t, session.MachineLoad{PerCore: 8}, nil)
	_, err := execDelegate(t, "spawn", "worker", "--force-load", "--harness", "claude", "--brief", "Review the changes")
	if err == nil || !strings.Contains(err.Error(), "no work item") {
		t.Fatalf("expected work item validation after load check, got %v", err)
	}
}

func TestLoadBeforeRunCreation(t *testing.T) {
	dir := delegateRunProject(t)
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(`{"delegate":{"minFreeSwapMiB":999999999}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"spawn", "worker", "--brief", "hello"}, {"run", "codex", "exec", "-o", "own.md", "x"}} {
		_, err := execDelegate(t, args...)
		if err == nil || !strings.Contains(err.Error(), "999999999") || !strings.Contains(err.Error(), "wait") || strings.Contains(err.Error(), "--cloud") != (args[0] == "spawn") {
			t.Errorf("%s: %v", args[0], err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".wipnote"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("store changed: %v %v", entries, err)
	}
}

func init() {
	readMachineLoad = func() (session.MachineLoad, error) { return session.MachineLoad{FreeSwapMiB: 1024}, nil }
}

func fakeLoad(t *testing.T, m session.MachineLoad, err error) {
	old := readMachineLoad
	t.Cleanup(func() { readMachineLoad = old })
	readMachineLoad = func() (session.MachineLoad, error) { return m, err }
}

func TestLoadReadWarning(t *testing.T) {
	delegateRunProject(t)
	fakeLoad(t, session.MachineLoad{FreeSwapMiB: -1}, errors.New("metrics unavailable"))
	out, err := execDelegate(t, "run", "codex", "exec", "-o", "own.md", "x")
	if err != nil || strings.Count(out, "metrics unavailable") != 1 {
		t.Fatalf("%s %v", out, err)
	}
}

func TestLoadAfterStdin(t *testing.T) {
	delegateRunProject(t)
	in := strings.NewReader("hello")
	old := readMachineLoad
	t.Cleanup(func() { readMachineLoad = old })
	readMachineLoad = func() (session.MachineLoad, error) {
		if in.Len() != 0 {
			t.Error("load read before stdin finished")
		}
		return session.MachineLoad{PerCore: 9}, nil
	}
	cmd := delegateCmd()
	cmd.SetIn(in)
	cmd.SetArgs([]string{"spawn", "worker", "--brief-file", "-"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "9 per core") {
		t.Fatalf("expected refusal, got %v", err)
	}
	_, err := execDelegate(t, "spawn", "worker", "--brief", "x", "--brief-file", "-")
	if err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("invalid brief reached load check: %v", err)
	}
}

func TestLoadPartialRead(t *testing.T) {
	delegateRunProject(t)
	for _, tc := range []struct {
		m    session.MachineLoad
		want string
	}{
		{session.MachineLoad{PerCore: 8, FreeSwapMiB: -1}, "8 per core"},
		{session.MachineLoad{FreeSwapMiB: 12}, "12 MiB"},
		{session.MachineLoad{Workers: 8, FreeSwapMiB: -1}, "8 local workers"},
	} {
		fakeLoad(t, tc.m, errors.Join(errors.New("missing first"), errors.New("missing second")))
		out, err := execDelegate(t, "spawn", "worker")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Count(out, "warning:") != 2 || strings.Count(out, "missing first") != 1 || strings.Count(out, "missing second") != 1 {
			t.Errorf("want %s and two warnings, got %v %.140s", tc.want, err, out)
		}
	}
}

func TestLoadProgressRefusal(t *testing.T) {
	delegateRunProject(t)
	fakeLoad(t, session.MachineLoad{PerCore: 8, FreeSwapMiB: 1024}, nil)
	cmd := delegateCmd()
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"run", "--progress", "--", "claude", "-p", "review"})
	err := cmd.Execute()
	const want = `run=- state=failed error="delegate: load 8 per core exceeds 4. Please wait or use --force-load"`
	if err == nil || strings.TrimSpace(out.String()) != want {
		t.Fatalf("progress %q, err %v", out.String(), err)
	}
}
