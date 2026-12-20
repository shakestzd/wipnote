package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
)

// launchFixture stubs both harness binaries and returns a project with an
// empty store. The features folder marks it as one: a bare .wipnote/ is no
// store since bug-3b6dcfb8, and a launch writes no config into such a folder.
func launchFixture(t *testing.T) string {
	t.Helper()
	root, binDir := t.TempDir(), t.TempDir()
	for _, name := range []string{"claude", "codex"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("WIPNOTE_NO_AUTO_SERVE", "1")
	t.Setenv("WIPNOTE_NO_AUTO_WRITER", "1")
	t.Setenv("WIPNOTE_OTEL_ENABLED", "0")
	t.Setenv("WIPNOTE_DB_PATH", filepath.Join(root, "wipnote.db"))
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	t.Setenv(hooks.DelegateRunEnv, "")
	return root
}

func claudeLaunch(t *testing.T, root string, lean bool) {
	t.Helper()
	if err := launchClaude(LaunchOpts{Mode: "default", ProjectRoot: root, NoOrchestrator: lean}); err != nil {
		t.Fatalf("launchClaude: %v", err)
	}
}

func codexLaunch(t *testing.T, root string) {
	t.Helper()
	if err := execCodex(codexLaunchOpts{ProjectRoot: root, Mode: codexLaunchModeDefault}); err != nil {
		t.Fatalf("execCodex: %v", err)
	}
}

func wantGuidanceConfig(t *testing.T, root string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".wipnote", "orchestrator.json"))
	if err != nil {
		t.Fatalf("launch wrote no orchestrator.json: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, data)
	}
	if cfg["mode"] != "guidance" || cfg["enabled"] != true {
		t.Fatalf("config = %s, want enabled guidance", data)
	}
}

func TestClaudeLaunch_WritesGuidanceConfig(t *testing.T) {
	root := launchFixture(t)
	claudeLaunch(t, root, false)
	wantGuidanceConfig(t, root)
}

func TestCodexLaunch_WritesGuidanceConfig(t *testing.T) {
	root := launchFixture(t)
	codexLaunch(t, root)
	wantGuidanceConfig(t, root)
}

func TestLaunch_KeepsExistingConfig(t *testing.T) {
	for name, body := range map[string]string{
		"disabled": `{"enabled":false}`,
		"strict":   `{"enabled":true,"mode":"strict","violations":2,"max_violations":3}`,
	} {
		t.Run(name, func(t *testing.T) {
			root := launchFixture(t)
			path := filepath.Join(root, ".wipnote", "orchestrator.json")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			claudeLaunch(t, root, false)
			codexLaunch(t, root)
			got, err := os.ReadFile(path)
			if err != nil || string(got) != body {
				t.Fatalf("config changed: %q (err %v), want %q", got, err, body)
			}
		})
	}
}

func TestLaunch_LeanAndDelegateWriteNoConfig(t *testing.T) {
	cases := map[string]func(t *testing.T, root string){
		"claude --no-orchestrator-prompt": func(t *testing.T, root string) { claudeLaunch(t, root, true) },
		"claude delegate": func(t *testing.T, root string) {
			t.Setenv(hooks.DelegateRunEnv, "dlg-test")
			claudeLaunch(t, root, false)
		},
		"codex delegate": func(t *testing.T, root string) {
			t.Setenv(hooks.DelegateRunEnv, "dlg-test")
			codexLaunch(t, root)
		},
	}
	for name, launch := range cases {
		t.Run(name, func(t *testing.T) {
			root := launchFixture(t)
			launch(t, root)
			if _, err := os.Stat(filepath.Join(root, ".wipnote", "orchestrator.json")); !os.IsNotExist(err) {
				t.Fatalf("orchestrator.json must not exist, stat err=%v", err)
			}
		})
	}
}
