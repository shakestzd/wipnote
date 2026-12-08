package main

// Regressions from the review of the first limit warning commit (feat-033fec2e).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/limits"
)

func TestScopedLineAvoidsClaudeWorkersWhenAnAccountLimitIsHot(t *testing.T) {
	const want = "Limit warn: weekly Fable at 74%, resets Thu Dec 10 11:00 TST. " +
		"Delegate coding and research to `--harness codex` or `--harness antigravity`."
	for _, kind := range []string{"weekly_all", "five_hour"} {
		t.Run(kind, func(t *testing.T) {
			dir := warnProject(t)
			reading(t, kind, "", 75, 0)
			reading(t, "weekly_scoped", "Fable", 74, 0)
			// The cap may defer the scoped line to the next prompt.
			got := injected(t, "user-prompt", dir, "") + "\n" + injected(t, "user-prompt", dir, "")
			if !strings.Contains(got, want) || strings.Contains(got, "--profile") {
				t.Fatalf("got %q\nwant line %q", got, want)
			}
		})
	}
}

func TestHookSourceSkipsAHistoryOverOneMegabyte(t *testing.T) {
	dir := warnProject(t)
	reading(t, "weekly_all", "", 95, 0)
	path := filepath.Join(limits.DefaultStore().Dir, "limits.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pad := func(size int) {
		t.Helper()
		body := string(data) + strings.Repeat("\n", size-len(data))
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pad(1 << 20)
	if got := hooks.Limits.Hot(dir, usageNow()); len(got) != 1 {
		t.Fatalf("at 1 MB: %v", got)
	}
	pad(1<<20 + 1)
	if got := hooks.Limits.Hot(dir, usageNow()); len(got) != 0 {
		t.Fatalf("over 1 MB: %v", got)
	}
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("prompt over 1 MB: %q", got)
	}
}
