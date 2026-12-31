package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

const ownerConfig = `[plugins."wipnote@wipnote"]
enabled=true
[plugins."extra@local"]
enabled=false
[plugins."desktop@tools"]
enabled=true
[mcp_servers.docs]
command="private-command"
enabled=false
[mcp_servers.chat]
command="other"
`

func workerConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(ownerConfig), 0600); err != nil {
		t.Fatal(err)
	}
	return home
}

func checkWorkerLayer(t *testing.T, home string, info Info, extra, docs bool) string {
	t.Helper()
	name := argAfter(info.Flags, "--profile")
	if !strings.HasPrefix(name, "wipnote-") || slices.Contains(info.Flags, "--dangerously-bypass-hook-trust") {
		t.Fatalf("unsafe or missing profile: %q", info.Flags)
	}
	path := filepath.Join(home, name+".config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]map[string]map[string]bool
	if err := toml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(got["plugins"]) != 3 || len(got["mcp_servers"]) != 2 {
		t.Fatalf("unexpected tables: %s", data)
	}
	for key, want := range map[string]bool{"wipnote@wipnote": true, "extra@local": extra, "desktop@tools": false, "docs": docs, "chat": false} {
		group := "mcp_servers"
		if strings.Contains(key, "@") {
			group = "plugins"
		}
		if on, ok := got[group][key]["enabled"]; !ok || on != want {
			t.Errorf("%s enabled want %v: %s", key, want, data)
		}
	}
	if b, err := os.ReadFile(filepath.Join(home, "config.toml")); err != nil || string(b) != ownerConfig {
		t.Fatal("owner config changed")
	}
	return path
}

func TestCodexWorkerLayers(t *testing.T) {
	home := workerConfig(t)
	e := newEnv(t)
	for i, name := range []string{"w1", "w2"} {
		o := e.opts(name)
		o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
		o.Harness, o.Profile = HarnessCodex, ""
		if i == 1 {
			o.Plugins = []string{"extra"}
			o.MCP = []string{"docs"}
		}
		s, err := Spawn(ctxBG, e.deps, o)
		if err != nil {
			t.Fatal(err)
		}
		info, _ := ReadInfo(e.runFolder(s.Run))
		if i == 0 {
			if strings.Join(s.Plugins, ",") != "wipnote@wipnote" || len(s.MCP) != 0 {
				t.Errorf("default plugins=%v mcp=%v", s.Plugins, s.MCP)
			}
			t.Cleanup(func() { checkWorkerLayer(t, home, info, false, false) })
		} else {
			if strings.Join(s.Plugins, ",") != "wipnote@wipnote,extra@local" || strings.Join(s.MCP, ",") != "docs" {
				t.Errorf("plugins=%v mcp=%v", s.Plugins, s.MCP)
			}
			checkWorkerLayer(t, home, info, true, true)
		}
	}
}

func TestCodexWorkerResume(t *testing.T) {
	home := workerConfig(t)
	e := newEnv(t)
	o := e.opts("w1")
	o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
	o.Harness, o.Profile = HarnessCodex, "review"
	run := stoppedWorker(t, e, o, "sid-a")
	old, _ := ReadInfo(e.runFolder(run))
	path := checkWorkerLayer(t, home, old, false, false)
	if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	next := e.resumeOpts("w2")
	next.Brief = ""
	next.ReadCodexConfig = o.ReadCodexConfig
	s, info := resume(t, e, next, "w1")
	if argAfter(info.Flags, "--sandbox") != "read-only" || len(s.MCP) != 0 {
		t.Fatalf("resume: %+v", info)
	}
	checkWorkerLayer(t, home, info, false, false)
}

func TestCodexWorkerRejectsUnknown(t *testing.T) {
	home := workerConfig(t)
	e := newEnv(t)
	for _, tc := range []struct {
		plugins, mcp []string
		valid        string
	}{
		{[]string{"unknown"}, nil, "desktop@tools, extra@local, wipnote@wipnote"},
		{nil, []string{"unknown"}, "chat, docs"},
	} {
		o := e.opts("w1")
		o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
		o.Harness, o.Profile, o.Plugins, o.MCP = HarnessCodex, "", tc.plugins, tc.mcp
		_, err := Spawn(ctxBG, e.deps, o)
		if !errors.Is(err, ErrBadSetup) || !strings.Contains(err.Error(), tc.valid) {
			t.Errorf("wanted %s, got %v", tc.valid, err)
		}
	}
	if entries, _ := os.ReadDir(home); len(entries) != 1 {
		t.Fatalf("unexpected files %v", entries)
	}
}

func TestCodexWorkerFull(t *testing.T) {
	home := workerConfig(t)
	e := newEnv(t)
	o := e.opts("w1")
	o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
	o.Harness = HarnessCodex
	s, err := Spawn(ctxBG, e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := ReadInfo(e.runFolder(s.Run))
	if entries, _ := os.ReadDir(home); len(entries) != 1 || hasFlag(info.Flags, "--profile") || strings.Join(s.Plugins, ",") != "desktop@tools,wipnote@wipnote" || strings.Join(s.MCP, ",") != "chat" {
		t.Fatalf("full setup: %+v", info)
	}
}

func TestCodexWorkerReservedOverrides(t *testing.T) {
	for _, flags := range [][]string{{"--profile", "other"}, {"-pother"}, {"--dangerously-bypass-hook-trust"}, {"-c", "plugins.extra.enabled=true"}, {"--config=mcp_servers.chat.enabled=true"}} {
		if err := checkExtra(SpawnOptions{Harness: HarnessCodex, Extra: flags}); err == nil {
			t.Errorf("accepted %v", flags)
		}
	}
}

func TestCodexWorkerResumeAddsPlugin(t *testing.T) {
	home := workerConfig(t)
	e := newEnv(t)
	o := e.opts("w1")
	o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
	o.Harness, o.Profile, o.MCP = HarnessCodex, "", []string{"docs"}
	stoppedWorker(t, e, o, "sid-a")
	add := e.resumeOpts("w2")
	add.Brief = ""
	add.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
	add.Plugins = []string{"extra"}
	_, info := resume(t, e, add, "w1")
	if strings.Count(strings.Join(info.Flags, " "), "--profile") != 1 {
		t.Errorf("duplicate profile %q", info.Flags)
	}
	checkWorkerLayer(t, home, info, true, true)
}

func TestCodexWorkerContainerSelection(t *testing.T) {
	home := workerConfig(t)
	e, _, _ := containerEnv(t)
	o := e.containerOpts("w1", HarnessCodex)
	o.CodexOptIn = true
	o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
	o.MCP = []string{"docs"}
	s, err := Spawn(ctxBG, e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	argv, err := ContainerBoot(ctxBG, e.deps.Store, s.Run, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(argv, `WIPNOTE_CODEX_WORKER_SELECTION={"mcp":["docs"],"plugins":["wipnote@wipnote"]}`) || !strings.HasPrefix(argAfter(argv, "--profile"), "wipnote-worker-") {
		t.Errorf("missing container profile: %q", argv)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 1 {
		t.Errorf("container profile written on the host: %v", entries)
	}
}

func TestCodexWorkerEmptyListsVisible(t *testing.T) {
	data, err := json.Marshal(Spawned{Harness: HarnessCodex, Plugins: []string{"wipnote@wipnote"}})
	if err != nil || !strings.Contains(string(data), `"mcp":[]`) {
		t.Errorf("missing explicit MCP list: %s %v", data, err)
	}
}

func TestCodexRejectLegacyProfile(t *testing.T) {
	home := workerConfig(t)
	writeJSON(t, filepath.Join(home, "config.toml"), "profile='private-name'\n"+ownerConfig)
	e := newEnv(t)
	o := revisionOpts(t, e, home)
	o.CheckCodexPlugin = func(string) error {
		t.Error("reached plugin setup with an unsupported profile")
		return nil
	}
	_, err := Spawn(ctxBG, e.deps, o)
	if !errors.Is(err, ErrBadSetup) || !strings.Contains(err.Error(), "profile") ||
		!strings.Contains(err.Error(), "remove") || !strings.Contains(err.Error(), "NAME.config.toml") ||
		strings.Contains(err.Error(), "private-name") {
		t.Errorf("expected redacted migration advice, got %v", err)
	}
}
