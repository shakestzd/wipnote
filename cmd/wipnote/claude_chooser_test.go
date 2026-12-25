package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/internal/launcher"
)

func TestPromptLaunchIntent_DefaultsToNewWork(t *testing.T) {
	var out bytes.Buffer
	intent, err := promptLaunchIntent(strings.NewReader("\n"), &out, "claude", dbpkg.HarnessGroupedResumableSessions{
		SameHarness: []dbpkg.ResumableSession{{
			WorkItemID:    "feat-a",
			Title:         "Alpha",
			Type:          "feature",
			Harness:       "claude",
			LastActivity:  "2026-06-16T12:00:00Z",
			LastSessionID: "sess-a",
		}},
	})
	if err != nil {
		t.Fatalf("promptLaunchIntent() error = %v", err)
	}
	if intent.Kind != launcher.LaunchIntentNew {
		t.Fatalf("intent.Kind = %q, want %q", intent.Kind, launcher.LaunchIntentNew)
	}
	if !strings.Contains(out.String(), "Start or continue in Claude:") {
		t.Fatalf("prompt output missing harness heading:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Start something new") {
		t.Fatalf("prompt output missing new-work option:\n%s", out.String())
	}
}

func TestPromptLaunchIntent_ClaudeResumeSelection(t *testing.T) {
	intent, err := promptLaunchIntent(strings.NewReader("2\n"), &bytes.Buffer{}, "claude", dbpkg.HarnessGroupedResumableSessions{
		SameHarness: []dbpkg.ResumableSession{{
			WorkItemID:       "feat-a",
			Title:            "Alpha",
			Type:             "feature",
			Harness:          "claude",
			LastActivity:     "2026-06-16T12:00:00Z",
			LastSessionID:    "sess-a",
			ExecWorktreePath: ".claude/worktrees/feat-a",
		}},
	})
	if err != nil {
		t.Fatalf("promptLaunchIntent() error = %v", err)
	}
	if intent.Kind != launcher.LaunchIntentContinue {
		t.Fatalf("intent.Kind = %q, want %q", intent.Kind, launcher.LaunchIntentContinue)
	}
	if intent.WorkItemID != "feat-a" {
		t.Fatalf("intent.WorkItemID = %q, want feat-a", intent.WorkItemID)
	}
	if intent.ResumeSessionID != "sess-a" {
		t.Fatalf("intent.ResumeSessionID = %q, want sess-a", intent.ResumeSessionID)
	}
	if intent.SessionHarness != "claude" {
		t.Fatalf("intent.SessionHarness = %q, want claude", intent.SessionHarness)
	}
	if !intent.Explicit {
		t.Fatal("intent.Explicit = false, want true")
	}
}

func TestPromptLaunchIntent_CrossHarnessContinueDoesNotForceResume(t *testing.T) {
	intent, err := promptLaunchIntent(strings.NewReader("2\n"), &bytes.Buffer{}, "claude", dbpkg.HarnessGroupedResumableSessions{
		CrossHarness: []dbpkg.ResumableSession{{
			WorkItemID:       "feat-b",
			Title:            "Bravo",
			Type:             "bug",
			Harness:          "codex",
			LastActivity:     "2026-06-16T11:00:00Z",
			LastSessionID:    "sess-b",
			ExecWorktreePath: ".claude/worktrees/feat-b",
		}},
	})
	if err != nil {
		t.Fatalf("promptLaunchIntent() error = %v", err)
	}
	if intent.Kind != launcher.LaunchIntentContinue {
		t.Fatalf("intent.Kind = %q, want %q", intent.Kind, launcher.LaunchIntentContinue)
	}
	if intent.WorkItemID != "feat-b" {
		t.Fatalf("intent.WorkItemID = %q, want feat-b", intent.WorkItemID)
	}
	if intent.ResumeSessionID != "" {
		t.Fatalf("intent.ResumeSessionID = %q, want empty for cross-harness continue", intent.ResumeSessionID)
	}
	if intent.SessionHarness != "codex" {
		t.Fatalf("intent.SessionHarness = %q, want codex", intent.SessionHarness)
	}
}

func TestPromptLaunchIntent_GroupsSameHarnessBeforeCrossHarness(t *testing.T) {
	var out bytes.Buffer
	intent, err := promptLaunchIntent(strings.NewReader("2\n"), &out, "codex", dbpkg.HarnessGroupedResumableSessions{
		SameHarness: []dbpkg.ResumableSession{{
			WorkItemID:       "feat-codex",
			Title:            "Codex Row",
			Type:             "feature",
			Harness:          "codex",
			LastActivity:     "2026-06-16T10:00:00Z",
			LastSessionID:    "sess-codex",
			ExecWorktreePath: ".claude/worktrees/feat-codex",
		}},
		CrossHarness: []dbpkg.ResumableSession{{
			WorkItemID:       "feat-cross",
			Title:            "Cross Row",
			Type:             "feature",
			Harness:          "claude",
			LastActivity:     "2026-06-16T11:00:00Z",
			LastSessionID:    "sess-cross",
			ExecWorktreePath: ".claude/worktrees/feat-cross",
		}},
	})
	if err != nil {
		t.Fatalf("promptLaunchIntent() error = %v", err)
	}
	if intent.WorkItemID != "feat-codex" || intent.ResumeSessionID != "sess-codex" {
		t.Fatalf("picked intent = %+v, want same-harness transcript resume", intent)
	}
	rendered := out.String()
	for _, want := range []string{
		"2. Continue feat-codex  Codex Row",
		"3. Continue feat-cross  Cross Row · from Claude",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("prompt output missing %q:\n%s", want, rendered)
		}
	}
	// Codex has no session browser yet, so no browse row is offered.
	if strings.Contains(rendered, browseSessionsLabel) {
		t.Fatalf("codex picker should not offer the browse row:\n%s", rendered)
	}
}

func TestShouldOfferLaunchIntentChooser(t *testing.T) {
	tests := []struct {
		name     string
		opts     chooserEligibility
		wantShow bool
	}{
		{
			name: "interactive default launch shows chooser",
			opts: chooserEligibility{
				TTY:       true,
				CI:        false,
				ResumeID:  "",
				WorkItem:  "",
				InPlace:   false,
				ExtraArgs: nil,
			},
			wantShow: true,
		},
		{
			name: "non tty bypasses chooser",
			opts: chooserEligibility{
				TTY: false,
				CI:  false,
			},
			wantShow: false,
		},
		{
			name: "ci bypasses chooser",
			opts: chooserEligibility{
				TTY: true,
				CI:  true,
			},
			wantShow: false,
		},
		{
			name: "explicit resume bypasses chooser",
			opts: chooserEligibility{
				TTY:      true,
				ResumeID: "sess-a",
			},
			wantShow: false,
		},
		{
			name: "explicit work item bypasses chooser",
			opts: chooserEligibility{
				TTY:      true,
				WorkItem: "feat-a",
			},
			wantShow: false,
		},
		{
			name: "targeted launch bypasses chooser",
			opts: chooserEligibility{
				TTY:      true,
				Targeted: true,
			},
			wantShow: false,
		},
		{
			name: "in place bypasses chooser",
			opts: chooserEligibility{
				TTY:     true,
				InPlace: true,
			},
			wantShow: false,
		},
		{
			name: "explicit continue bypasses chooser",
			opts: chooserEligibility{
				TTY:              true,
				ExplicitContinue: true,
			},
			wantShow: false,
		},
		{
			name: "yolo bypasses chooser",
			opts: chooserEligibility{
				TTY:  true,
				Yolo: true,
			},
			wantShow: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldOfferLaunchIntentChooser(tt.opts)
			if got != tt.wantShow {
				t.Fatalf("shouldOfferLaunchIntentChooser() = %v, want %v", got, tt.wantShow)
			}
		})
	}
}

func TestResolveLaunchIntentForDefaultLaunch_PickerOffByDefault(t *testing.T) {
	original := chooseLaunchIntentFn
	defer func() { chooseLaunchIntentFn = original }()
	t.Setenv("WIPNOTE_LAUNCH_PICKER", "")

	calls := 0
	chooseLaunchIntentFn = func(_, _, _ string, _ io.Reader, _ io.Writer) (launcher.LaunchIntent, error) {
		calls++
		return launcher.NewWorkIntent(), nil
	}
	intent, err := resolveLaunchIntentForDefaultLaunch("/repo", "/repo", "claude", chooserEligibility{TTY: true}, strings.NewReader(""), io.Discard)
	if err != nil {
		t.Fatalf("resolveLaunchIntentForDefaultLaunch() error = %v", err)
	}
	if calls != 0 {
		t.Fatalf("chooser called %d times, want 0 (picker is opt-in)", calls)
	}
	if intent.Kind != launcher.LaunchIntentNew {
		t.Fatalf("intent.Kind = %q, want %q", intent.Kind, launcher.LaunchIntentNew)
	}
}

func TestResolveLaunchIntentForDefaultLaunch_InteractiveUsesChooser(t *testing.T) {
	original := chooseLaunchIntentFn
	defer func() { chooseLaunchIntentFn = original }()
	t.Setenv("WIPNOTE_LAUNCH_PICKER", "1")

	for _, harness := range []string{"codex", "gemini", "antigravity"} {
		t.Run(harness, func(t *testing.T) {
			calls := 0
			chooseLaunchIntentFn = func(projectRoot, canonicalRoot, gotHarness string, in io.Reader, out io.Writer) (launcher.LaunchIntent, error) {
				calls++
				if gotHarness != harness {
					t.Fatalf("harness = %q, want %q", gotHarness, harness)
				}
				return launcher.ContinueWorkIntent("feat-picked", harness, "sess-picked", ".claude/worktrees/feat-picked", true), nil
			}

			intent, err := resolveLaunchIntentForDefaultLaunch("/repo", "/repo", harness, chooserEligibility{TTY: true}, strings.NewReader(""), io.Discard)
			if err != nil {
				t.Fatalf("resolveLaunchIntentForDefaultLaunch() error = %v", err)
			}
			if calls != 1 {
				t.Fatalf("chooser called %d times, want 1", calls)
			}
			if intent.Kind != launcher.LaunchIntentContinue {
				t.Fatalf("intent.Kind = %q, want %q", intent.Kind, launcher.LaunchIntentContinue)
			}
			if intent.WorkItemID != "feat-picked" {
				t.Fatalf("intent.WorkItemID = %q, want feat-picked", intent.WorkItemID)
			}
		})
	}
}

// --- New TDD tests for slice 2 ---

// TestPromptLaunchIntent_NonTTYBypass verifies that when out is a non-TTY writer
// (bytes.Buffer), the huh TUI is not invoked and the numeric fallback runs instead.
// Input "1\n" means "start something new" — no TUI should have been called.
func TestPromptLaunchIntent_NonTTYBypass(t *testing.T) {
	original := runSelectTUIFn
	defer func() { runSelectTUIFn = original }()

	tuiCalled := false
	runSelectTUIFn = func(_ io.Reader, _ io.Writer, _ string, _ []huh.Option[int]) (int, error) {
		tuiCalled = true
		return 0, nil
	}

	var out bytes.Buffer
	// out is *bytes.Buffer (not *os.File) so isTTYWriter returns false => TUI skipped.
	intent, err := promptLaunchIntent(strings.NewReader("1\n"), &out, "claude", dbpkg.HarnessGroupedResumableSessions{
		SameHarness: []dbpkg.ResumableSession{{
			WorkItemID: "feat-a", Harness: "claude", LastSessionID: "sess-a",
		}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tuiCalled {
		t.Fatal("huh TUI was invoked on non-TTY writer, expected bypass")
	}
	if intent.Kind != launcher.LaunchIntentNew {
		t.Fatalf("intent.Kind = %q, want %q", intent.Kind, launcher.LaunchIntentNew)
	}
}

// TestPromptLaunchIntent_UserAbortCancels verifies that an explicit user abort
// from the huh TUI (Ctrl-C / Esc -> huh.ErrUserAborted) cancels the launch by
// propagating the error, rather than silently falling through to the numeric
// reader and starting new work. Uses the isTTYWriterFn seam to force the TUI
// path on a bytes.Buffer.
func TestPromptLaunchIntent_UserAbortCancels(t *testing.T) {
	origTUI := runSelectTUIFn
	origTTY := isTTYWriterFn
	defer func() { runSelectTUIFn = origTUI; isTTYWriterFn = origTTY }()

	isTTYWriterFn = func(io.Writer) bool { return true }
	runSelectTUIFn = func(_ io.Reader, _ io.Writer, _ string, _ []huh.Option[int]) (int, error) {
		return 0, huh.ErrUserAborted
	}

	grouped := dbpkg.HarnessGroupedResumableSessions{
		SameHarness: []dbpkg.ResumableSession{{
			WorkItemID: "feat-abort", Harness: "claude", LastSessionID: "sess-abort",
		}},
	}
	var out bytes.Buffer
	intent, err := promptLaunchIntent(strings.NewReader(""), &out, "claude", grouped)
	if !errors.Is(err, huh.ErrUserAborted) {
		t.Fatalf("err = %v, want huh.ErrUserAborted (launch must cancel on abort)", err)
	}
	if intent.Kind == launcher.LaunchIntentContinue {
		t.Fatalf("intent.Kind = %q; abort must NOT resolve to a continue intent", intent.Kind)
	}
	// The numeric menu must NOT have been printed (no fall-through on abort).
	if strings.Contains(out.String(), "Choose how to launch") {
		t.Fatalf("numeric fallback menu was printed after abort; want immediate cancel. out=%q", out.String())
	}
}

// --- Slice 4 tests ---

func TestApplyClaudeLaunchIntent(t *testing.T) {
	intent := launcher.LaunchIntent{
		Kind:            launcher.LaunchIntentContinue,
		Explicit:        true,
		WorkItemID:      "feat-a",
		SessionHarness:  "claude",
		ResumeSessionID: "0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b",
	}
	got := applyClaudeLaunchIntent("", "", intent)
	if got.resumeID != "0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b" {
		t.Fatalf("resumeID = %q, want the Claude session id", got.resumeID)
	}
	if got.workItem != "feat-a" {
		t.Fatalf("workItem = %q, want feat-a", got.workItem)
	}
	if got.mode != "continue" {
		t.Fatalf("mode = %q, want continue", got.mode)
	}

	cross := applyClaudeLaunchIntent("", "", launcher.LaunchIntent{
		Kind:           launcher.LaunchIntentContinue,
		Explicit:       true,
		WorkItemID:     "feat-b",
		SessionHarness: "codex",
	})
	if cross.resumeID != "" {
		t.Fatalf("cross-harness resumeID = %q, want empty", cross.resumeID)
	}
	if cross.workItem != "feat-b" {
		t.Fatalf("cross-harness workItem = %q, want feat-b", cross.workItem)
	}
	if cross.mode != "continue" {
		t.Fatalf("cross-harness mode = %q, want continue", cross.mode)
	}
}
