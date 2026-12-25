package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/launcher"
)

func execCapableBase(t *testing.T) string {
	t.Helper()
	base := os.Getenv("GOTMPDIR")
	if base == "" {
		base = os.Getenv("TMPDIR")
	}
	if base == "" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "wipnote-gotmp-")
	if err != nil {
		t.Fatalf("mkdir exec-capable tmp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func execCapableTempDir(t *testing.T) string {
	t.Helper()
	base := execCapableBase(t)
	t.Setenv("TMPDIR", base)
	return t.TempDir()
}

func TestRequireWipnoteOnPathAcceptsWipnoteBinary(t *testing.T) {
	binDir := execCapableTempDir(t)
	wipnotePath := filepath.Join(binDir, "wipnote")
	if err := os.WriteFile(wipnotePath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake wipnote: %v", err)
	}
	t.Setenv("PATH", binDir)

	if err := requireWipnoteOnPath(); err != nil {
		t.Fatalf("requireWipnoteOnPath() error = %v, want nil", err)
	}
}

func TestRequireWipnoteOnPathRejectsOnlyLegacyBinary(t *testing.T) {
	binDir := execCapableTempDir(t)
	// Legacy binary name is intentionally insufficient after the wipnote rename.
	legacyPath := filepath.Join(binDir, "htmlgraph")
	if err := os.WriteFile(legacyPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake legacy binary: %v", err)
	}
	t.Setenv("PATH", binDir)

	err := requireWipnoteOnPath()
	if err == nil {
		t.Fatal("requireWipnoteOnPath() error = nil, want missing wipnote error")
	}
	if got := err.Error(); !strings.Contains(got, "wipnote binary not found on PATH") {
		t.Fatalf("error = %q, want wipnote PATH guidance", got)
	}
}

// makeDevProject creates a minimal fake project with .wipnote/ and plugin/
// so that resolveProjectPluginDirFrom and findWipnoteDir succeed in tests.
func makeDevProject(t *testing.T) string {
	t.Helper()
	tmpDir := t.TempDir()
	// .wipnote/ marks the project root
	if err := os.MkdirAll(filepath.Join(tmpDir, ".wipnote"), 0755); err != nil {
		t.Fatalf("makeDevProject: mkdir .wipnote: %v", err)
	}
	// plugin/.claude-plugin/plugin.json required by devLaunchPluginDir
	pluginJSON := filepath.Join(tmpDir, "plugin", ".claude-plugin", "plugin.json")
	if err := os.MkdirAll(filepath.Dir(pluginJSON), 0755); err != nil {
		t.Fatalf("makeDevProject: mkdir plugin: %v", err)
	}
	if err := os.WriteFile(pluginJSON, []byte(`{"name":"wipnote","version":"0.1.0"}`), 0644); err != nil {
		t.Fatalf("makeDevProject: write plugin.json: %v", err)
	}
	return tmpDir
}

// TestDevLaunchPluginDir_ReturnsPluginFromSourceRoot verifies that devLaunchPluginDir
// returns the plugin/ directory under the supplied sourceRoot.
func TestDevLaunchPluginDir_ReturnsPluginFromSourceRoot(t *testing.T) {
	root := makeDevProject(t)
	pluginDir, err := devLaunchPluginDir(root)
	if err != nil {
		t.Fatalf("devLaunchPluginDir() error = %v", err)
	}
	wantSuffix := filepath.Join(root, "plugin")
	if !strings.HasSuffix(pluginDir, "plugin") || !strings.HasPrefix(pluginDir, root) {
		t.Fatalf("devLaunchPluginDir() = %q, want path under %q ending in 'plugin'", pluginDir, root)
	}
	_ = wantSuffix
}

// TestDevLaunchPluginDir_ErrorWhenNoPlugin verifies devLaunchPluginDir fails
// gracefully when no plugin/ structure can be found.
func TestDevLaunchPluginDir_ErrorWhenNoPlugin(t *testing.T) {
	emptyDir := t.TempDir()
	// Create .wipnote but no plugin/
	if err := os.MkdirAll(filepath.Join(emptyDir, ".wipnote"), 0755); err != nil {
		t.Fatalf("mkdir .wipnote: %v", err)
	}
	_, err := devLaunchPluginDir(emptyDir)
	if err == nil {
		t.Fatal("devLaunchPluginDir() error = nil, want error when plugin/ absent")
	}
	if !strings.Contains(err.Error(), "could not find plugin/ directory") {
		t.Fatalf("error = %q, want 'could not find plugin/ directory'", err.Error())
	}
}

// TestDevLaunchChooserSuppression_NonTTY verifies that resolveClaudeIntentIsolation
// suppresses the chooser on non-TTY (CI / piped stdin) and returns NewWorkIntent.
// This mirrors the invariant for launchClaudeDefault — dev mode must honour the
// same TTY/CI gate.
func TestDevLaunchChooserSuppression_NonTTY(t *testing.T) {
	// Swap chooseLaunchIntentFn so we can detect if it was called.
	original := chooseLaunchIntentFn
	defer func() { chooseLaunchIntentFn = original }()

	called := false
	chooseLaunchIntentFn = func(projectRoot, canonicalRoot, harness string, in io.Reader, out io.Writer) (launcher.LaunchIntent, error) {
		called = true
		return launcher.ContinueWorkIntent("feat-picked", harness, "sess-picked", "", true), nil
	}

	root := makeDevProject(t)
	// CI=true forces non-interactive path (TTY detection also false in tests)
	t.Setenv("CI", "true")

	lctx, err := resolveClaudeIntentIsolation(root, "", "", "", false, false, nil)
	if err != nil {
		t.Fatalf("resolveClaudeIntentIsolation() error = %v", err)
	}
	if called {
		t.Fatal("chooser was called on non-TTY/CI launch — should be suppressed")
	}
	if lctx.intentResult.intent.Kind != launcher.LaunchIntentNew {
		t.Fatalf("intent.Kind = %q, want %q (NewWork for suppressed chooser)", lctx.intentResult.intent.Kind, launcher.LaunchIntentNew)
	}
}
