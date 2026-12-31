package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

func TestCodexRevisionBootHome(t *testing.T) {
	dir := delegateSessionProject(t)
	t.Chdir(dir)
	t.Setenv("CODEX_HOME", "other")
	store, _ := runstore.New(dir)
	row, err := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Open(delegationledger.Record{Mode: delegationledger.ModeInteractive, Harness: "codex", Name: "w1", WorkItem: workitem.GenerateID("feature", t.Name())})
	if err != nil {
		t.Fatal(err)
	}
	rf, err := store.CreateRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := rf.WriteFile("session.json", []byte(`{"run":"`+row.ID+`","name":"w1","harness":"codex","codex_home":"/tmp/spawn-home"}`)); err != nil {
		t.Fatal(err)
	}
	_, env, err := delegateBootPlan(t.Context(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "CODEX_HOME=/tmp/spawn-home") || slices.Contains(env, "CODEX_HOME=other") {
		t.Error("boot did not replace CODEX_HOME")
	}
}

func TestCodexRevisionHostPreflight(t *testing.T) {
	dir := delegateSessionProject(t)
	id := workitem.GenerateID("feature", t.Name())
	writeFeature(t, filepath.Join(dir, ".wipnote"), id)
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("PATH", t.TempDir())
	for _, manifest := range []bool{false, true} {
		home := isolateCodexHome(t, map[string]string{"config.toml": "# untouched"})
		if manifest {
			writeFiles(t, home, map[string]string{"plugins/cache/wipnote/wipnote/1/.codex-plugin/plugin.json": `{"name":"wipnote"}`})
		}
		_, err := execDelegate(t, "spawn", "w1", "--harness", "codex", "--work-item", id)
		if err == nil || !strings.Contains(err.Error(), "wipnote codex --init") {
			t.Errorf("manifest=%v: %v", manifest, err)
		}
		if files, _ := filepath.Glob(filepath.Join(home, "*.config.toml")); len(files) != 0 {
			t.Errorf("created %v", files)
		}
	}
}

func TestCodexRevisionContainerSetup(t *testing.T) {
	installedWorkerHome(t, "[plugins.\"wipnote@wipnote\"]\nenabled=false\n", workerHooks)
	t.Setenv(session.RunEnv, "dlg-1234567890ab")
	t.Setenv("WIPNOTE_DELEGATE_PLACE", "container")
	t.Setenv(session.CodexSelectionEnv, "{}")
	if _, err := prepareCodexMarketplace(codexConfigPath(), t.TempDir(), codexMarketplaceSourceBundled, false, &[]string{"--profile", "wipnote-worker-placeholder"}); err != nil {
		t.Fatal(err)
	}
	if !isCodexPluginEnabledAt(codexConfigPath()) {
		t.Error("container skipped normal setup")
	}
}

func TestCodexRevisionDocs(t *testing.T) {
	for name, help := range map[string]string{"spawn": delegateSpawnCmd().Long, "profiles": delegateProfilesCmd().Long} {
		for _, want := range []string{"standard, review, full", "--plugin", "--mcp", "--resume", "--container", "stay"} {
			if !strings.Contains(help, want) {
				t.Errorf("%s lacks %s", name, want)
			}
		}
	}
	for _, path := range []string{"../../docs/design/delegate.md", "../../CHANGELOG.md"} {
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), "Codex workers start with only the wipnote plugin") {
			t.Errorf("missing Codex defaults in %s: %v", path, err)
		}
	}
}
