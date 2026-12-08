package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/limits"
)

func storedUsage(t *testing.T, age time.Duration) {
	t.Helper()
	err := limits.DefaultStore().Append(limits.Snapshot{Provider: "claude", Kind: "weekly_all", Percent: 1,
		ResetsAt: usageNow().Add(time.Hour), TakenAt: usageNow().Add(-age), Source: "usage_report", Provenance: "official"})
	if err != nil {
		t.Fatal(err)
	}
}

func probed(argvFile string) bool {
	_, err := os.Stat(argvFile)
	return err == nil
}

func TestUsageRefreshIfOlderSkipsAFreshSnapshot(t *testing.T) {
	_, argvFile := usageProject(t)
	storedUsage(t, 10*time.Minute)
	out, err := runUsage("refresh", "--if-older", "15m")
	if err != nil || out != "" || probed(argvFile) {
		t.Fatalf("out %q err %v probed %v", out, err, probed(argvFile))
	}
}

func TestUsageRefreshIfOlderProbesAStaleSnapshot(t *testing.T) {
	_, argvFile := usageProject(t)
	storedUsage(t, 20*time.Minute)
	envFile := filepath.Join(t.TempDir(), "env")
	t.Setenv("STUB_ENV", envFile)
	if out, err := runUsage("refresh", "--if-older", "15m"); err != nil || !probed(argvFile) {
		t.Fatalf("out %q err %v probed %v", out, err, probed(argvFile))
	}
	env, _ := os.ReadFile(envFile)
	for _, want := range []string{"WIPNOTE_USAGE_PROBE=1\n", "WIPNOTE_HEADLESS=1\n"} {
		if !strings.Contains(string(env), want) {
			t.Errorf("probe env lacks %q", want)
		}
	}
	if os.Getenv("WIPNOTE_USAGE_PROBE") != "" || os.Getenv("WIPNOTE_HEADLESS") != "" {
		t.Error("probe env leaked into the caller")
	}
}

func TestUsageRefreshWithoutTheFlagIgnoresAge(t *testing.T) {
	_, argvFile := usageProject(t)
	storedUsage(t, time.Minute)
	if out, err := runUsage("refresh"); err != nil || !probed(argvFile) {
		t.Fatalf("out %q err %v", out, err)
	}
}

func TestUsageRefreshExitsWhenTheLockIsHeld(t *testing.T) {
	_, argvFile := usageProject(t)
	unlock, ok, err := limits.DefaultStore().TryProbeLock(usageNow())
	if err != nil || !ok {
		t.Fatalf("lock %v %v", ok, err)
	}
	defer unlock()
	if out, err := runUsage("refresh", "--if-older", "15m"); err != nil || out != "" {
		t.Fatalf("auto out %q err %v", out, err)
	}
	if out, err := runUsage("refresh"); err != nil || !strings.Contains(out, "already running") {
		t.Fatalf("manual out %q err %v", out, err)
	}
	if probed(argvFile) {
		t.Fatal("a second probe ran")
	}
}

func TestUsageRefreshIfOlderIsGuardedByEnv(t *testing.T) {
	for _, name := range []string{"WIPNOTE_USAGE_PROBE", "WIPNOTE_DELEGATE_RUN"} {
		t.Run(name, func(t *testing.T) {
			_, argvFile := usageProject(t)
			t.Setenv(name, "1")
			if out, err := runUsage("refresh", "--if-older", "15m"); err != nil || out != "" || probed(argvFile) {
				t.Fatalf("out %q err %v probed %v", out, err, probed(argvFile))
			}
		})
	}
}

// hookStarts is a project with a stale snapshot and a fake process starter.
func hookStarts(t *testing.T) (dir string, starts *[]time.Duration) {
	t.Helper()
	dir, _ = usageProject(t)
	storedUsage(t, time.Hour)
	starts = &[]time.Duration{}
	prev := usageStart
	usageStart = func(_ string, every time.Duration) error { *starts = append(*starts, every); return nil }
	t.Cleanup(func() { usageStart = prev })
	return dir, starts
}

func runHookStdin(t *testing.T, sub, payload string) string {
	t.Helper()
	in := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(in, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = f, w
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut; f.Close() }()
	err = runHookNamed(sub, func(*hooks.CloudEvent) (*hooks.HookResult, error) {
		return &hooks.HookResult{Continue: true}, nil
	})
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(r)
	return string(out)
}

func hookPayload(dir string) string {
	return `{"session_id":"sess-usage-hook","cwd":"` + dir + `","prompt":"hello"}`
}

func TestHookStartsOneRefreshForAStaleSnapshot(t *testing.T) {
	for _, sub := range []string{"session-start", "user-prompt"} {
		t.Run(sub, func(t *testing.T) {
			dir, starts := hookStarts(t)
			runHookStdin(t, sub, hookPayload(dir))
			runHookStdin(t, sub, hookPayload(dir))
			if len(*starts) != 1 || (*starts)[0] != 15*time.Minute {
				t.Fatalf("starts %v", *starts)
			}
		})
	}
}

func TestHookStartsNone(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string) (sub string){
		"probe env":    func(t *testing.T, _ string) string { t.Setenv("WIPNOTE_USAGE_PROBE", "1"); return "user-prompt" },
		"delegate env": func(t *testing.T, _ string) string { t.Setenv("WIPNOTE_DELEGATE_RUN", "dlg-x"); return "user-prompt" },
		"headless env": func(t *testing.T, _ string) string { t.Setenv("WIPNOTE_HEADLESS", "1"); return "user-prompt" },
		"other hook":   func(*testing.T, string) string { return "stop" },
		"refreshMinutes": func(t *testing.T, dir string) string {
			err := os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(`{"usage":{"refreshMinutes":0}}`), 0o644)
			if err != nil {
				t.Fatal(err)
			}
			return "user-prompt"
		},
		"fresh": func(t *testing.T, _ string) string { storedUsage(t, time.Minute); return "user-prompt" },
		"lock": func(t *testing.T, _ string) string {
			if _, ok, err := limits.DefaultStore().TryProbeLock(usageNow()); !ok || err != nil {
				t.Fatal(err)
			}
			return "user-prompt"
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			dir, starts := hookStarts(t)
			runHookStdin(t, arrange(t, dir), hookPayload(dir))
			if len(*starts) != 0 {
				t.Fatalf("starts %v", *starts)
			}
		})
	}
}

func TestHookOutputIgnoresAStartFailure(t *testing.T) {
	dir, _ := hookStarts(t)
	t.Setenv("WIPNOTE_USAGE_PROBE", "1")
	want := runHookStdin(t, "session-start", hookPayload(dir))
	os.Unsetenv("WIPNOTE_USAGE_PROBE")
	for name, start := range map[string]func(string, time.Duration) error{
		"error": func(string, time.Duration) error { return errors.New("boom") },
		"panic": func(string, time.Duration) error { panic("boom") },
	} {
		usageStart = start
		_ = os.Remove(filepath.Join(limits.DefaultStore().Dir, "refresh.stamp"))
		if got := runHookStdin(t, "session-start", hookPayload(dir)); got != want {
			t.Errorf("%s: output %q, want %q", name, got, want)
		}
	}
}

func TestUsageStartDetachesWithoutWaiting(t *testing.T) {
	dir, _ := usageProject(t)
	tmp := t.TempDir()
	done := filepath.Join(tmp, "done")
	exe := filepath.Join(tmp, "fake-wipnote")
	script := "#!/bin/sh\nsleep 2\necho \"$@\"\npwd -P\necho oops >&2\n: > " + done + "\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	usageExe = func() (string, error) { return exe, nil }
	t.Cleanup(func() { usageExe = os.Executable })
	began := time.Now()
	if err := startUsageRefresh(dir, 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("waited %v", took)
	}
	for deadline := time.Now().Add(20 * time.Second); !probed(done); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("child never finished")
		}
	}
	log, _ := os.ReadFile(filepath.Join(limits.DefaultStore().Dir, "refresh.log"))
	real, _ := filepath.EvalSymlinks(dir)
	want := "--project-dir " + dir + " usage refresh --if-older 15m0s\n" + real + "\noops\n"
	if string(log) != want {
		t.Fatalf("log %q, want %q", log, want)
	}
}
