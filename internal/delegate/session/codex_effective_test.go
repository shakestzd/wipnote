package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEffectiveProjectSelection(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.CodexProjectDirs = trustedProject
	writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), `
[plugins."wipnote@wipnote"]
enabled=false
[plugins."extra@local"]
enabled=false
[mcp_servers.docs]
enabled=false
[mcp_servers."selected.dot"]
enabled=false
`)
	o.Plugins = []string{"extra@local", "wipnote@wipnote"}
	o.MCP = []string{"docs", "selected.dot"}
	warning, err := o.projectOverrides()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"plugins.wipnote@wipnote.enabled=true", "plugins.extra@local.enabled=true", "mcp_servers.docs.enabled=true"} {
		if !slices.Contains(o.codexOverrides, want) {
			t.Errorf("missing %s in %q", want, o.codexOverrides)
		}
	}
	if !strings.Contains(warning, "selected.dot") {
		t.Errorf("missing warning %q", warning)
	}
}

func TestEffectiveResumeRecordedHome(t *testing.T) {
	home, other := workerConfig(t), t.TempDir()
	e := newEnv(t)
	o := revisionOpts(t, e, home)
	stoppedWorker(t, e, o, "sid-recorded")
	next := e.resumeOpts("w2")
	next.Brief = ""
	next.MCP = []string{"docs"}
	next.ReadCodexConfig = CodexConfigReader(filepath.Join(other, "config.toml"))
	_, info := resume(t, e, next, "w1")
	if info.CodexHome != home {
		t.Errorf("boot home=%q want %q", info.CodexHome, home)
	}
	checkWorkerLayer(t, home, info, false, true)
}

func TestEffectiveResumeEffort(t *testing.T) {
	for _, o := range []SpawnOptions{{MCP: []string{"docs"}}, {Plugins: []string{"extra"}}} {
		o.Harness, o.Effort = HarnessCodex, "high"
		old := Info{Setup: Setup{Effort: "low"}, Flags: []string{"-c", `model_reasoning_effort="low"`}}
		if err := inheritSetup(&o, old); err != nil {
			t.Fatal(err)
		}
		if err := harnessFlags(ctxBG, &o); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(o.Flags, []string{"-c", `model_reasoning_effort="high"`}) {
			t.Errorf("effort %q", o.Flags)
		}
	}
}

func TestEffectiveProfileOverrides(t *testing.T) {
	for _, args := range [][]string{{"-c", "profile='other'"}, {"--config=profiles.other.model='other'"}} {
		if err := checkExtra(SpawnOptions{Harness: HarnessCodex, Extra: args}); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestEffectiveContainerFlags(t *testing.T) {
	flags := []string{"-s", "read-only", "-c", "sandbox_mode='read-only'", "--config=default_permissions='x'", "--full-auto", "--approve-for-me", "--not-so-yolo", "--yolo", "--dangerously-bypass-approvals-and-sandbox", "-m", "kept"}
	got := codexSandboxFlags(flags, true, "")
	if !slices.Equal(got, []string{"--sandbox", "danger-full-access", "-m", "kept"}) {
		t.Errorf("container flags %q", got)
	}
}

func TestEffectiveContainerName(t *testing.T) {
	home := workerConfig(t)
	path := filepath.Join(home, "config.toml")
	for _, want := range []string{`{"plugins":["extra"]}`, `{ "plugins": ["extra@local","wipnote@wipnote"] }`} {
		if _, err := WriteContainerCodexLayer(path, want, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := filepath.Glob(filepath.Join(home, "wipnote-worker-*.config.toml"))
	if len(entries) != 1 {
		t.Errorf("same selection created %d profiles", len(entries))
	}
}

func TestEffectiveContainerFullUnknown(t *testing.T) {
	e, _, _ := containerEnv(t)
	o := e.containerOpts("w1", HarnessCodex)
	o.CodexOptIn = true
	o.Profile = "full"
	o.ReadCodexConfig = CodexConfigReader(filepath.Join(t.TempDir(), "config.toml"))
	s, err := Spawn(ctxBG, e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"mcp":null`, `"plugins":null`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s: %s", want, b)
		}
	}
}

func TestEffectiveProjectOnlyMCP(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.MCP = []string{"project-only"}
	err := o.codexLayer()
	if err == nil || !strings.Contains(err.Error(), "project-only servers") {
		t.Errorf("unhelpful error %v", err)
	}
	data, err := os.ReadFile("../../../docs/design/delegate.md")
	if err != nil || !strings.Contains(string(data), "project-only servers") {
		t.Errorf("missing project-only guidance %v", err)
	}
}

func TestEffectiveProjectPlaceholder(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.CodexProjectDirs = trustedProject
	writeJSON(t, filepath.Join(o.Cwd, ".codex"), "")
	if _, err := o.projectOverrides(); err != nil {
		t.Errorf("empty project placeholder: %v", err)
	}
}

func TestEffectiveProjectHooks(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.CodexProjectDirs = trustedProject
	writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[features]\nhooks=false\n")
	if _, err := o.projectOverrides(); err == nil || !strings.Contains(err.Error(), "hooks") {
		t.Errorf("accepted project hook disable: %v", err)
	}
}

func TestEffectiveFullProjectWipnote(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.Profile = "full"
	o.Plugins = []string{"wipnote@wipnote"}
	o.CodexProjectDirs = trustedProject
	writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[plugins.'wipnote@wipnote']\nenabled=false\n")
	if _, err := o.projectOverrides(); err != nil || !slices.Contains(o.codexOverrides, "plugins.wipnote@wipnote.enabled=true") {
		t.Errorf("missing full override %v %v", o.codexOverrides, err)
	}
}

func TestEffectiveProjectLegacyHooks(t *testing.T) {
	o := revisionOpts(t, newEnv(t), workerConfig(t))
	o.CodexProjectDirs = trustedProject
	for _, tc := range []struct {
		settings string
		refuse   bool
	}{
		{"codex_hooks=false", true},
		{"codex_hooks=false\nhooks=true", false},
		{"codex_hooks=true\nhooks=false", true},
		{"plugins=false", true},
	} {
		writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[features]\n"+tc.settings)
		if _, err := o.projectOverrides(); (err != nil) != tc.refuse {
			t.Errorf("settings %q refuse=%t, got %v", tc.settings, tc.refuse, err)
		}
	}
}

func TestEffectiveWorkerLaunchDir(t *testing.T) {
	for _, linked := range []bool{false, true} {
		o := revisionOpts(t, newEnv(t), workerConfig(t))
		o.CodexProjectDirs = trustedProject
		o.Root = o.Cwd
		o.Cwd = filepath.Join(o.Root, "sub")
		target := o.Root
		if linked {
			o.WorkDir = t.TempDir()
			target = o.WorkDir
		}
		writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[features]\nhooks=false\n")
		writeJSON(t, filepath.Join(target, ".codex", "config.toml"), "[mcp_servers.launch]\ncommand='true'\n")
		if _, err := o.projectOverrides(); err != nil || !slices.Contains(o.codexOverrides, "mcp_servers.launch.enabled=false") {
			t.Errorf("linked=%v: launch overrides %v, %v", linked, o.codexOverrides, err)
		}
	}
}
