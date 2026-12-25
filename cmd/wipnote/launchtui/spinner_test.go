package launchtui

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// TestRunWithSpinner_NonTTYPassthrough verifies the graceful-degrade contract:
// off a TTY, RunWithSpinner calls fn, then emits a plain (no ANSI) ✓ or ✗
// resolution line. fn's output and the resolution line both appear; no lipgloss
// color codes are emitted (feat-e97607b3, bug-7be9b180, roborev-605).
func TestRunWithSpinner_NonTTYPassthrough(t *testing.T) {
	var buf bytes.Buffer
	calls := 0
	err := RunWithSpinner(&buf, "Preparing worktree", func(w io.Writer) error {
		calls++
		_, _ = io.WriteString(w, "  Worktree: /tmp/wt (branch: feat-x)\n")
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("fn should be called exactly once, got %d", calls)
	}
	output := buf.String()
	// Both fn output and the resolution label must appear.
	if !strings.Contains(output, "Preparing worktree") {
		t.Errorf("off-TTY output must include the label; got %q", output)
	}
	if !strings.Contains(output, "Worktree: /tmp/wt (branch: feat-x)") {
		t.Errorf("off-TTY output must include fn's output; got %q", output)
	}
	// Resolution label must be ✓ (success) and ANSI-free.
	if !strings.Contains(output, "✓ Preparing worktree") {
		t.Errorf("off-TTY resolution label should be prefixed with ✓; got %q", output)
	}
	if strings.ContainsAny(output, "\x1b") {
		t.Errorf("off-TTY output must not contain ANSI escape sequences; got %q", output)
	}
}

// TestRunWithSpinner_NonTTYErrorPropagates verifies fn's error is returned
// unchanged, fn's output passes through, and a ✗ resolution line is emitted
// (not ✓ — failed operations must not get a misleading success mark in CI logs).
func TestRunWithSpinner_NonTTYErrorPropagates(t *testing.T) {
	var buf bytes.Buffer
	sentinel := errors.New("worktree add failed")
	err := RunWithSpinner(&buf, "Preparing worktree", func(w io.Writer) error {
		_, _ = io.WriteString(w, "  Warning: boom\n")
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error to propagate, got %v", err)
	}
	output := buf.String()
	if !strings.Contains(output, "Warning: boom") {
		t.Errorf("fn output should still pass through on error; got %q", output)
	}
	if !strings.Contains(output, "✗ Preparing worktree") {
		t.Errorf("off-TTY error path must emit ✗ resolution label; got %q", output)
	}
	if strings.Contains(output, "✓ Preparing worktree") {
		t.Errorf("off-TTY error path must NOT emit ✓ (success) label; got %q", output)
	}
}

// TestIsTTYWriter_NonTTY verifies common non-terminal writers are detected as
// non-TTY so the spinner takes the plain passthrough path.
func TestIsTTYWriter_NonTTY(t *testing.T) {
	if isTTYWriter(&bytes.Buffer{}) {
		t.Error("bytes.Buffer must not be reported as a TTY")
	}
	if isTTYWriter(io.Discard) {
		t.Error("io.Discard must not be reported as a TTY")
	}
}
