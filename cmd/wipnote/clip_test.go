package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// clipTestEnv runs the clipper in a temp folder with no user config. The
// package's TestMain may still point it at a test store; either place is fine.
func clipTestEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("CLAUDE_PROJECT_DIR", dir)
	t.Setenv("WIPNOTE_USAGE_GUARD", "")
	t.Chdir(dir)
}

func TestClip_PreservesExitCode(t *testing.T) {
	clipTestEnv(t)
	for cmd, want := range map[string]int{"true": 0, "exit 3": 3, "false": 1, "kill -TERM $$": 128 + 15} {
		var code int
		captureStdout(t, func() { code = runClip([]string{cmd}) })
		if code != want {
			t.Errorf("runClip(%q) = %d, want %d", cmd, code, want)
		}
	}
	var code int
	captureStdout(t, func() { code = runClip([]string{"sh", "-c", "exit 7"}) })
	if code != 7 {
		t.Errorf("argv form exit = %d, want 7", code)
	}
}

func TestClip_SmallOutputPassesThrough(t *testing.T) {
	clipTestEnv(t)
	out := captureStdout(t, func() { runClip([]string{"printf 'a\\nb\\n'; echo err >&2"}) })
	if out != "a\nb\nerr\n" {
		t.Errorf("output = %q", out)
	}
}

func TestClip_BigOutputRecoverableFromFile(t *testing.T) {
	clipTestEnv(t)
	var code int
	out := captureStdout(t, func() { code = runClip([]string{"seq 1 5000; exit 2"}) })
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(out, "\n1\n") && !strings.HasPrefix(out, "1\n") || !strings.Contains(out, "\n5000\n") {
		t.Errorf("head or tail missing:\n%s", out)
	}
	if strings.Contains(out, "\n2500\n") {
		t.Error("a middle line reached the output")
	}
	m := regexp.MustCompile(`full output: (\S+\.log)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no footer path:\n%s", out)
	}
	full, err := os.ReadFile(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(full), "\n"); lines != 5000 {
		t.Errorf("saved file has %d lines, want 5000", lines)
	}
	if filepath.Base(filepath.Dir(m[1])) != "clips" && !strings.HasPrefix(filepath.Base(filepath.Dir(m[1])), "wipnote-clips") {
		t.Errorf("clip saved at %s", m[1])
	}
}

func TestClip_SwitchedOffPassesEverything(t *testing.T) {
	clipTestEnv(t)
	t.Setenv("WIPNOTE_USAGE_GUARD", "off")
	var code int
	out := captureStdout(t, func() { code = runClip([]string{"seq 1 3000"}) })
	if code != 0 || strings.Count(out, "\n") != 3000 || strings.Contains(out, "wipnote clip") {
		t.Errorf("switched-off clip changed output (%d lines)", strings.Count(out, "\n"))
	}
}

func TestStatuslineUsageSegment_RecordsSessionUnits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store := filepath.Join(t.TempDir(), ".wipnote")
	tr := filepath.Join(t.TempDir(), "s.jsonl")
	_ = os.WriteFile(tr, []byte(`{"type":"assistant","timestamp":"2026-12-12T10:00:00Z","message":{"id":"m1","usage":{"input_tokens":0,"cache_read_input_tokens":300000,"output_tokens":0}}}`+"\n"), 0o644)
	in := `{"session_id":"s1","transcript_path":"` + tr + `","context_window":{"current_usage":{"input_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":300000}},"prompt_cache":{"warm":false}}`
	seg := statuslineUsageSegment(store, []byte(in), "s1", "feat-x")
	for _, want := range []string{"ctx 300k", "cache cold", "30k this session"} {
		if !strings.Contains(seg, want) {
			t.Errorf("segment %q missing %q", seg, want)
		}
	}
	if seg := statuslineUsageSegment("", []byte(in), "s1", ""); !strings.Contains(seg, "ctx 300k") || strings.Contains(seg, "session") {
		t.Errorf("no-store segment = %q", seg)
	}
}
