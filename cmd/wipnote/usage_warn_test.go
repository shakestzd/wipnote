package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/limits"
)

const warnSess = "99998888-7777-6666-5555-444433332222"

const (
	scopedRule = "Delegate coding and research with `wipnote delegate spawn --profile standard` or `--profile simple`, or to `--harness codex`."
	sharedRule = "Delegate to `--harness codex` or `--harness antigravity`. Claude workers draw on this limit too."
)

// warnProject is a project with a fixed clock, a fixed zone and no refresh.
func warnProject(t *testing.T) string {
	t.Helper()
	dir, _ := usageProject(t)
	t.Setenv("WIPNOTE_DELEGATE_RUN", "")
	t.Setenv("WIPNOTE_USAGE_PROBE", "")
	prevStart, prevZone := usageStart, time.Local
	usageStart = func(string, time.Duration) error { return nil }
	time.Local = time.FixedZone("TST", 2*3600)
	t.Cleanup(func() { usageStart, time.Local = prevStart, prevZone })
	return dir
}

// reading stores one snapshot taken age before the fixed clock.
func reading(t *testing.T, kind, scope string, percent float64, age time.Duration) {
	t.Helper()
	err := limits.DefaultStore().Append(limits.Snapshot{Provider: "claude", Kind: kind, Scope: scope, Percent: percent,
		ResetsAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), TakenAt: usageNow().Add(-age),
		Source: "usage_report", Provenance: "official"})
	if err != nil {
		t.Fatal(err)
	}
}

// injected runs one hook and returns the limit lines in its context.
func injected(t *testing.T, sub, dir, source string) string {
	t.Helper()
	out := runHookStdin(t, sub, `{"session_id":"`+warnSess+`","cwd":"`+dir+`","prompt":"hi","source":"`+source+`"}`)
	var resp struct {
		Hook struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
		Context string `json:"additionalContext"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	var lines []string
	for _, line := range strings.Split(resp.Hook.Context+"\n"+resp.Context, "\n") {
		if strings.HasPrefix(line, "Limit ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func TestPromptSaysNothingBelowTheThreshold(t *testing.T) {
	dir := warnProject(t)
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("empty history: %q", got)
	}
	reading(t, "weekly_all", "", 69, 0)
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("below threshold: %q", got)
	}
}

func TestPromptWarnsOnceAndAgainWhenTheLevelRises(t *testing.T) {
	dir := warnProject(t)
	reading(t, "weekly_scoped", "Fable", 74, time.Minute)
	want := "Limit warn: weekly Fable at 74%, resets Thu Dec 10 11:00 TST. " + scopedRule
	if got := injected(t, "user-prompt", dir, ""); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("repeated: %q", got)
	}
	reading(t, "weekly_scoped", "Fable", 91, 0)
	got := injected(t, "user-prompt", dir, "")
	if !strings.HasPrefix(got, "Limit critical: weekly Fable at 91%") {
		t.Fatalf("rise: %q", got)
	}
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("critical repeated: %q", got)
	}
}

func TestSessionStartWarnsAndRepeatsAfterCompactOrResume(t *testing.T) {
	dir := warnProject(t)
	reading(t, "five_hour", "", 80, 0)
	want := "Limit warn: 5-hour at 80%, resets Thu Dec 10 11:00 TST. " + sharedRule
	if got := injected(t, "session-start", dir, "startup"); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("repeated: %q", got)
	}
	for _, source := range []string{"compact", "resume"} {
		if got := injected(t, "session-start", dir, source); got != want {
			t.Fatalf("after %s: %q", source, got)
		}
	}
}

func TestPromptWarnsOnAProjectionBelowThePercentThreshold(t *testing.T) {
	dir := warnProject(t)
	reading(t, "weekly_all", "", 20, time.Hour)
	reading(t, "weekly_all", "", 40, 0)
	want := "Limit warn: weekly all-models at 40%, resets Thu Dec 10 11:00 TST, runs out about Mon Dec 7 19:00 TST. " + sharedRule
	if got := injected(t, "user-prompt", dir, ""); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPromptIgnoresAStaleMeter(t *testing.T) {
	dir := warnProject(t)
	reading(t, "weekly_all", "", 95, 7*time.Hour)
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestPromptStaysUnderTheCapAndDefersTheRest(t *testing.T) {
	dir := warnProject(t)
	reading(t, "five_hour", "", 75, 0)
	reading(t, "weekly_all", "", 76, 0)
	reading(t, "weekly_scoped", "Fable", 95, 0)
	first := injected(t, "user-prompt", dir, "")
	if len(first) >= 400 || !strings.HasPrefix(first, "Limit critical: weekly Fable") {
		t.Fatalf("first (%d chars): %q", len(first), first)
	}
	all := first
	for range 2 {
		next := injected(t, "user-prompt", dir, "")
		if len(next) >= 400 {
			t.Fatalf("%d chars: %q", len(next), next)
		}
		all += "\n" + next
	}
	for _, meter := range []string{"weekly Fable", "5-hour", "weekly all-models"} {
		if strings.Count(all, meter+" at ") != 1 {
			t.Errorf("%s not shown exactly once: %q", meter, all)
		}
	}
}

func TestPromptOffAtZeroWarnAndInsideAWorker(t *testing.T) {
	dir := warnProject(t)
	reading(t, "weekly_all", "", 95, 0)
	t.Setenv("WIPNOTE_DELEGATE_RUN", "dlg-1")
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("worker: %q", got)
	}
	t.Setenv("WIPNOTE_DELEGATE_RUN", "")
	config := filepath.Join(dir, ".wipnote", "config.json")
	if err := os.WriteFile(config, []byte(`{"usage":{"warnPercent":0}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := injected(t, "user-prompt", dir, ""); got != "" {
		t.Fatalf("warnPercent 0: %q", got)
	}
	if got := hooks.Limits.Hot(dir, usageNow()); len(got) != 0 {
		t.Fatalf("advisory source at warnPercent 0: %v", got)
	}
}

func TestHookSourceReadsTheStoredHistory(t *testing.T) {
	dir := warnProject(t)
	reading(t, "weekly_scoped", "Fable", 92, 0)
	got := hooks.Limits.Hot(dir, usageNow())
	if len(got) != 1 || got[0].Scope != "Fable" || got[0].Percent != 92 || !got[0].Critical {
		t.Fatalf("got %+v", got)
	}
}

func TestPostModelSwitchHookIsRegistered(t *testing.T) {
	cmd, _, err := hookCmd().Find([]string{"post-model-switch"})
	if err != nil || cmd.Name() != "post-model-switch" {
		t.Fatalf("cmd %v err %v", cmd.Name(), err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "plugin", "hooks", "hooks.json"))
	if err != nil || !strings.Contains(string(data), `"PostModelSwitch"`) || !strings.Contains(string(data), `"post-model-switch"`) {
		t.Fatalf("plugin hooks.json lacks PostModelSwitch (err %v)", err)
	}
}
