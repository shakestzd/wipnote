package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

const workerHooks = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"wipnote hook session-start --harness codex"}]}],"SessionEnd":[{"hooks":[{"type":"command","command":"wipnote hook session-end --harness codex"}]}],"Stop":[{"hooks":[{"type":"command","command":"wipnote hook stop --harness codex"}]}]}}`

func installedWorkerHome(t *testing.T, config, hooks string) string {
	t.Helper()
	old := codexSystemConfigPath
	codexSystemConfigPath = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { codexSystemConfigPath = old })
	t.Setenv("WIPNOTE_CODEX_DIR", filepath.Join(repoRootDir(t), "port", "packages", "codex-marketplace"))
	home := isolateCodexHome(t, map[string]string{"config.toml": config, "plugins/cache/wipnote/wipnote/1/.codex-plugin/plugin.json": `{"name":"wipnote","hooks":"./hooks.json"}`, "plugins/cache/wipnote/wipnote/1/hooks.json": hooks})
	t.Setenv("HOME", home)
	return home
}

func TestEffectiveHostPreflight(t *testing.T) {
	dir := delegateSessionProject(t)
	t.Chdir(dir)
	id := workitem.GenerateID("feature", t.Name())
	writeFeature(t, filepath.Join(dir, ".wipnote"), id)
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct{ config, hooks, profile, reason, fix string }{
		{"[features]\nplugins=false", workerHooks, "standard", "plugins", "config.toml"},
		{"[features]\nhooks=false", workerHooks, "standard", "hooks", "config.toml"},
		{"", strings.Replace(workerHooks, "SessionStart", "Other", 1), "standard", "SessionStart", "--init"},
		{"", strings.Replace(workerHooks, "Stop", "Other", 1), "standard", "Stop", "--init"},
		{"", workerHooks, "full", "wipnote@wipnote", "standard"},
		{"[plugins.\"wipnote@wipnote\"]\nenabled=false", workerHooks, "full", "wipnote@wipnote", "standard"},
	} {
		home := installedWorkerHome(t, tc.config, tc.hooks)
		_, err := execDelegate(t, "spawn", "w1", "--harness", "codex", "--work-item", id, "--profile", tc.profile)
		if err == nil || !strings.Contains(err.Error(), tc.reason) || !strings.Contains(err.Error(), tc.fix) {
			t.Errorf("need %s and %s: %v", tc.reason, tc.fix, err)
		}
		if data, _ := os.ReadFile(filepath.Join(home, "config.toml")); string(data) != tc.config {
			t.Error("changed owner config")
		}
	}
}

func TestEffectiveContainerPreflight(t *testing.T) {
	installedWorkerHome(t, "[plugins.\"wipnote@wipnote\"]\nenabled=true\n[features]\nhooks=false", workerHooks)
	t.Setenv(session.RunEnv, "dlg-1234567890ab")
	t.Setenv("WIPNOTE_DELEGATE_PLACE", "container")
	t.Setenv(session.CodexSelectionEnv, "{}")
	_, err := prepareCodexMarketplace(codexConfigPath(), t.TempDir(), codexMarketplaceSourceBundled, false, &[]string{})
	if err == nil || !strings.Contains(err.Error(), "hooks") {
		t.Errorf("container accepted disabled hooks: %v", err)
	}
}

func TestWorkerRequiredHooks(t *testing.T) {
	for _, tc := range []struct{ hooks, reason string }{
		{strings.Replace(workerHooks, "wipnote hook session-start --harness codex", "true", 1), "SessionStart"},
		{strings.Replace(workerHooks, "hook stop", "hook session-start", 1), "Stop"},
	} {
		if err := checkWorkerPlugin(installedWorkerHome(t, "", tc.hooks)); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("need %s: %v", tc.reason, err)
		}
	}
}

func TestWorkerProjectTrust(t *testing.T) {
	dir := t.TempDir()
	for _, level := range []string{"untrusted", "trusted"} {
		home := installedWorkerHome(t, "[projects.'"+dir+"']\ntrust_level='"+level+"'\n", workerHooks)
		got := workerProjectDirs(home, dir, nil)
		if len(got) > 0 != (level == "trusted") {
			t.Errorf("%s got %v", level, got)
		}
	}
}
