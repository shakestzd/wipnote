package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runArchBootstrapCapture runs "arch bootstrap" and returns captured stdout + error.
func runArchBootstrapCapture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	root := buildRoot()
	root.SetOut(&buf)
	root.SetArgs(append([]string{"arch", "bootstrap"}, args...))
	err := root.Execute()
	return buf.String(), err
}

// TestArchBootstrap_GracefulNoGit verifies bootstrap works when there is no git
// repo (hotspot section shows a graceful message instead of crashing).
func TestArchBootstrap_GracefulNoGit(t *testing.T) {
	// setupArchTestDir creates a temp dir with .wipnote/ but no .git.
	setupArchTestDir(t)

	out, err := runArchBootstrapCapture(t)
	if err != nil {
		t.Fatalf("arch bootstrap (no git): %v", err)
	}

	// Must still have the sections — hotspots section just shows no data.
	if !strings.Contains(out, "## Lineage Hotspots") {
		t.Errorf("brief missing hotspots section even without git:\n%s", out)
	}
}

// TestArchBootstrap_ExistingDocsNoFenceBreakout verifies that embedded ``` in
// CLAUDE.md / AGENTS.md does not break out of the indented block.
func TestArchBootstrap_ExistingDocsNoFenceBreakout(t *testing.T) {
	dir := setupArchTestDir(t)

	// Create a CLAUDE.md with embedded triple-backticks.
	claudeMd := filepath.Join(dir, "CLAUDE.md")
	content := "# Instructions\n\n```bash\necho test\n```\n\nDone."
	if err := os.WriteFile(claudeMd, []byte(content), 0o644); err != nil {
		t.Fatalf("create CLAUDE.md: %v", err)
	}

	out, err := runArchBootstrapCapture(t)
	if err != nil {
		t.Fatalf("arch bootstrap: %v", err)
	}

	// Verify the output includes the verbatim label to signal untrusted content.
	if !strings.Contains(out, "verbatim excerpt") {
		t.Errorf("brief should label content as 'verbatim excerpt':\n%s", out)
	}

	// Verify that the embedded ``` is indented (not a real fence).
	// The output should have 4-space-indented lines containing ```.
	lines := strings.Split(out, "\n")
	foundIndentedFence := false
	for _, line := range lines {
		if strings.HasPrefix(line, "    ") && strings.Contains(line, "```") {
			foundIndentedFence = true
			break
		}
	}
	if !foundIndentedFence {
		t.Errorf("embedded ``` should be 4-space indented to prevent fence breakout:\n%s", out)
	}
}

// TestArchAdd_DuplicateGlobSetOrderInsensitive verifies that glob-set duplicate
// detection is order-insensitive.
func TestArchAdd_DuplicateGlobSetOrderInsensitive(t *testing.T) {
	setupArchTestDir(t)

	if err := runArch(t,
		"add", "card-a",
		"--kind", "subsystem-map",
		"--created-by", "agent",
		"--body", "Card A.",
		"--paths", "internal/**,cmd/**",
	); err != nil {
		t.Fatalf("add card-a: %v", err)
	}

	// Same kind, reversed order — must still be rejected.
	err := runArch(t,
		"add", "card-b",
		"--kind", "subsystem-map",
		"--created-by", "agent",
		"--body", "Card B, reversed globs.",
		"--paths", "cmd/**,internal/**",
	)
	if err == nil {
		t.Fatal("expected error for duplicate glob set (reversed order)")
	}
}

// TestArchAdd_DifferentGlobSetAllowed verifies that overlapping but non-identical
// glob sets are allowed (dedup only triggers on exact-set equality).
func TestArchAdd_DifferentGlobSetAllowed(t *testing.T) {
	setupArchTestDir(t)

	if err := runArch(t,
		"add", "card-x",
		"--kind", "subsystem-map",
		"--created-by", "agent",
		"--body", "Card X.",
		"--paths", "internal/**,cmd/**",
	); err != nil {
		t.Fatalf("add card-x: %v", err)
	}

	// Different glob set (one element added) — must be allowed.
	if err := runArch(t,
		"add", "card-y",
		"--kind", "subsystem-map",
		"--created-by", "agent",
		"--body", "Card Y, different globs.",
		"--paths", "internal/**,cmd/**,core/**",
	); err != nil {
		t.Errorf("different glob set should be allowed, got: %v", err)
	}
}
