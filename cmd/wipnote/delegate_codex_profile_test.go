package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

func TestCodexWorkerLeavesOwnerConfig(t *testing.T) {
	const original = "[plugins.\"wipnote@wipnote\"]\nenabled = false\n"
	isolateCodexHome(t, map[string]string{"config.toml": original})
	t.Setenv(hooks.DelegateRunEnv, "worker")
	if _, err := prepareCodexMarketplace(codexConfigPath(), t.TempDir(), codexMarketplaceSourceBundled, false, &[]string{}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(codexConfigPath()); err != nil || string(data) != original {
		t.Fatalf("owner config changed: %s, %v", data, err)
	}
}
func TestCodexWorkerHelp(t *testing.T) {
	if !strings.Contains(delegateSpawnCmd().Long, "Codex workers start with only the wipnote plugin") {
		t.Error("missing Codex defaults")
	}
	if !strings.Contains(delegateSpawnCmd().Long, "NAME.config.toml") {
		t.Error("missing legacy profile migration advice")
	}
}

func TestCodexWorkerContainerLocalProfile(t *testing.T) {
	home := installedWorkerHome(t, "[plugins.\"wipnote@wipnote\"]\nenabled=true\n[plugins.\"container@local\"]\nenabled=true\n", workerHooks)
	t.Setenv(hooks.DelegateRunEnv, "dlg-1234567890ab")
	t.Setenv("WIPNOTE_DELEGATE_PLACE", "container")
	t.Setenv(session.CodexSelectionEnv, `{"plugins":["wipnote@wipnote"]}`)
	args := []string{"--profile", "wipnote-worker-original"}
	if _, err := prepareCodexMarketplace(codexConfigPath(), t.TempDir(), codexMarketplaceSourceBundled, false, &args); err != nil {
		t.Fatal(err)
	}
	if _, ok := os.LookupEnv(session.CodexSelectionEnv); ok {
		t.Error("container selection leaked into child commands")
	}
	entries, _ := filepath.Glob(filepath.Join(home, "wipnote-worker-*.config.toml"))
	if len(entries) != 1 || entries[0] != filepath.Join(home, args[1]+".config.toml") {
		t.Fatalf("missing local profile: %v", entries)
	}
	data, err := os.ReadFile(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	var layer struct {
		Plugins map[string]struct{ Enabled *bool }
	}
	if err := toml.Unmarshal(data, &layer); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"wipnote@wipnote": true, "container@local": false} {
		if enabled := layer.Plugins[name].Enabled; enabled == nil || *enabled != want {
			t.Errorf("want %s enabled=%t, got %s", name, want, data)
		}
	}
}

func TestCodexWorkerContainerProject(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeFiles(t, dir, map[string]string{".codex/config.toml": "[mcp_servers.project]\ncommand='true'\n"})
	for _, level := range []string{"trusted", "untrusted"} {
		installedWorkerHome(t, "[plugins.\"wipnote@wipnote\"]\nenabled=true\n[projects.'"+dir+"']\ntrust_level='"+level+"'\n", workerHooks)
		t.Setenv(hooks.DelegateRunEnv, "dlg-1234567890ab")
		t.Setenv("WIPNOTE_DELEGATE_PLACE", "container")
		t.Setenv(session.CodexSelectionEnv, "{}")
		args := []string{"--profile", "placeholder"}
		if _, err := prepareCodexMarketplace(codexConfigPath(), dir, codexMarketplaceSourceBundled, false, &args); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(args, " "), "mcp_servers.project.enabled=false") != (level == "trusted") {
			t.Errorf("%s container flags %q", level, args)
		}
	}
}

func TestCodexWorkerBaseChoices(t *testing.T) {
	for _, mode := range []string{"standard", "full"} {
		t.Run(mode, func(t *testing.T) {
			const cfg = "sandbox_mode='read-only'\napproval_policy='on-request'\n[plugins.'wipnote@wipnote']\nenabled=true"
			home := installedWorkerHome(t, cfg, workerHooks)
			t.Setenv(session.RunEnv, "dlg-1234567890ab")
			stubCodexHelp(t, "      --approve-for-me\n", nil)
			opts := codexLaunchOpts{ProjectRoot: t.TempDir(), WritableRoots: []string{t.TempDir()}}
			if mode == "standard" {
				layer, err := session.WriteContainerCodexLayer(codexConfigPath(), "{}", "", nil)
				if err != nil {
					t.Fatal(err)
				}
				opts.ExtraArgs = []string{"--profile", layer.Name}
				data, err := os.ReadFile(filepath.Join(home, layer.Name+".config.toml"))
				if err != nil {
					t.Fatal(err)
				}
				var got map[string]any
				if toml.Unmarshal(data, &got) != nil || len(got) != 2 || got["plugins"] == nil || got["mcp_servers"] == nil {
					t.Error("worker file should contain only plugin and server switches")
				}
			}
			applyCodexHostFlags("codex", &opts)
			args := strings.Join(buildCodexArgs(opts, 0, nil), " ")
			if !readCodexSandboxChoice(opts).ReadOnly || !codexApprovalChosen(opts) ||
				strings.Contains(args, "--approve-for-me") || strings.Contains(args, "workspace-write") {
				t.Error("worker lost the base sandbox or approval policy")
			}
		})
	}
}

func workerRepairHome(t *testing.T) string {
	tree := filepath.Join(repoRootDir(t), "port/packages/codex-marketplace")
	return installedWorkerHome(t, "[marketplaces.wipnote]\nsource='"+tree+"'\n[plugins.'wipnote@wipnote']\nenabled=true\n", workerHooks)
}

func TestCodexWorkerInitManifest(t *testing.T) {
	for _, body := range []string{"{", `{"name":"other","hooks":"./hooks.json"}`, `{"name":"wipnote","hooks":"other.json"}`, `{"name":"wipnote"}`} {
		home := workerRepairHome(t)
		writeFiles(t, home, map[string]string{"plugins/cache/wipnote/wipnote/1/.codex-plugin/plugin.json": body})
		if checkWorkerPlugin(home) == nil {
			t.Errorf("accepted %s", body)
		}
		if err := runCodexInit(true, false); err != nil {
			t.Fatal(err)
		}
		if err := checkWorkerPlugin(home); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(codexPluginCachePath(), "1")); !os.IsNotExist(err) {
			t.Errorf("init kept damaged manifest %s", body)
		}
	}
}

func TestCodexWorkerBundleFailure(t *testing.T) {
	home := workerRepairHome(t)
	t.Setenv("WIPNOTE_CODEX_DIR", t.TempDir())
	if _, err := prepareCodexBundledMarketplace(codexConfigPath()); err != nil {
		t.Errorf("an ordinary launch stopped: %v", err)
	}
	if err := runCodexInit(true, false); err == nil {
		t.Error("init ignored unreadable bundle")
	}
	if checkWorkerPlugin(home) == nil {
		t.Error("a worker started without a check of its plugin")
	}
	if _, err := os.Stat(filepath.Join(codexPluginCachePathAt(home), "1")); err != nil {
		t.Error("replaced cache")
	}
}

func TestCodexWorkerRepairFailure(t *testing.T) {
	workerRepairHome(t)
	parent := filepath.Dir(codexPluginCachePath())
	if err := os.Rename(parent, parent+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(parent, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runCodexInit(true, false); err == nil {
		t.Error("init succeeded with blocked cache")
	}
	if _, err := prepareCodexBundledMarketplace(codexConfigPath()); err != nil {
		t.Errorf("an ordinary launch stopped: %v", err)
	}
}

func TestCodexWorkerInvalidReference(t *testing.T) {
	home := workerRepairHome(t)
	tree := t.TempDir()
	writeFiles(t, tree, map[string]string{
		"marketplace.json":                 `{"plugins":[{"name":"wipnote","source":{"source":"local","path":"./plugin"}}]}`,
		"plugin/.codex-plugin/plugin.json": `{"name":"wipnote","hooks":"./hooks.json"}`,
		"plugin/hooks.json":                `{"hooks":{}}`,
	})
	t.Setenv("WIPNOTE_CODEX_DIR", tree)
	if err := runCodexInit(true, false); err == nil {
		t.Error("accepted empty reference")
	}
	if _, err := os.Stat(filepath.Join(codexPluginCachePathAt(home), "1")); err != nil {
		t.Error("replaced cache with invalid reference")
	}
}

func TestCodexWorkerSessionEndRepair(t *testing.T) {
	home := workerRepairHome(t)
	const missingEnd = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"wipnote hook session-start --harness codex"}]}],"Stop":[{"hooks":[{"type":"command","command":"wipnote hook stop --harness codex"}]}]}}`
	writeFiles(t, home, map[string]string{"plugins/cache/wipnote/wipnote/1/hooks.json": missingEnd})
	if err := checkWorkerPlugin(home); err == nil || !strings.Contains(err.Error(), "SessionEnd") {
		t.Errorf("want SessionEnd refusal, got %v", err)
	}
	if err := runCodexInit(true, false); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkerPlugin(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(codexPluginCachePath(), "1")); !os.IsNotExist(err) {
		t.Error("init kept cache missing SessionEnd")
	}
}
