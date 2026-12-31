package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gate"
)

func TestCheckNoCommandsNoLock(t *testing.T) {
	delegateSessionProject(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	cmd := checkCmd()
	cmd.SetArgs([]string{"--gate"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "quality gate skipped") {
		t.Fatalf("expected empty gate, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".wipnote", "locks", "check.lock")); !os.IsNotExist(err) {
		t.Fatalf("command-free gate created lock: %v", err)
	}
}

func TestCheckPlainManaged(t *testing.T) {
	root := delegateSessionProject(t)
	t.Setenv("HOME", t.TempDir())
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("EXPECTED_HOLDER", strconv.Itoa(os.Getpid()))
	module := filepath.Join(root, "packages", "go")
	if err := os.MkdirAll(module, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(module, "go.mod"), []byte("module example.com/plain\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\ntest \"$WIPNOTE_CHECK_HOLDER\" = \"$EXPECTED_HOLDER\" || { echo missing-holder; exit 1; }\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := checkCmd()
	cmd.SetArgs([]string{"--go-only"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("plain check ran without its holder marker: %v", err)
	}
}

func TestCheckPlainLockError(t *testing.T) {
	root := delegateSessionProject(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".wipnote", "locks", "check.lock")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/plain\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := checkCmd()
	cmd.SetArgs([]string{"--go-only"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(strings.ToLower(err.Error()), "is a directory") {
		t.Fatalf("lost lock error: %v", err)
	}
}

func TestCheckPlainStops(t *testing.T) {
	for name, run := range map[string]func(context.Context, string, bool) []gateResult{"Go": runGoGates, "Python": runPythonGates} {
		for _, reason := range []string{"lock", "cancel"} {
			t.Run(name+"/"+reason, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("WIPNOTE_CHECK_HOLDER", "")
				path := filepath.Join(home, ".wipnote", "locks", "check.lock")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if reason == "lock" {
					if err := os.MkdirAll(path, 0700); err != nil {
						t.Fatal(err)
					}
				} else {
					cancel()
				}
				got := run(ctx, t.TempDir(), false)
				if reason == "lock" && (len(got) != 1 || !errors.Is(got[0].err, gate.ErrCheckLock)) {
					t.Errorf("lock failure ran %d steps, want one", len(got))
				}
				if reason == "cancel" && len(got) != 0 {
					t.Errorf("cancelled check ran %d steps", len(got))
				}
			})
		}
	}
}
