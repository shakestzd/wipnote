package session

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func revisionOpts(t *testing.T, e *env, home string) SpawnOptions {
	t.Helper()
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessCodex, ""
	o.ReadCodexConfig = CodexConfigReader(filepath.Join(home, "config.toml"))
	return o
}

func TestCodexRevisionMissingConfig(t *testing.T) {
	for _, p := range []string{"", "full"} {
		home := t.TempDir()
		e := newEnv(t)
		o := revisionOpts(t, e, home)
		o.Profile = p
		if err := o.codexLayer(); err != nil {
			t.Errorf("%q missing file: %v", p, err)
		}
		if p == "full" && len(o.Flags) > 0 {
			t.Errorf("full flags %v", o.Flags)
		}
	}
}

func TestCodexRevisionProject(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[mcp_servers.project]\ncommand='true'\n")
	if _, err := o.projectOverrides(); err != nil || len(o.codexOverrides) != 0 {
		t.Errorf("untrusted project overrides %v, %v", o.codexOverrides, err)
	}
}

func trustedProject(home, cwd string, flags []string) []string { return []string{cwd} }

func TestCodexRevisionTrustedProject(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.CodexProjectDirs = trustedProject
	writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), `
[plugins."test@local"]
enabled=true
[plugins."extra@local"]
enabled=true
[plugins."dot.name@local"]
enabled=true
[mcp_servers.project]
command="never-in-flags"
[mcp_servers.off]
enabled=false
`)
	o.Plugins = []string{"extra"}
	s, err := Spawn(ctxBG, e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := ReadInfo(e.runFolder(s.Run))
	info.Flags = BootArgv("wipnote", info, "")[4:]
	if !slices.Contains(info.Flags, "plugins.test@local.enabled=false") || !slices.Contains(info.Flags, "mcp_servers.project.enabled=false") || strings.Contains(strings.Join(info.Flags, " "), "never-in-flags") || slices.Contains(info.Flags, "plugins.extra@local.enabled=false") || slices.Contains(info.Flags, "mcp_servers.off.enabled=false") {
		t.Errorf("project overrides %q", info.Flags)
	}
	if !strings.Contains(s.Warning, "dot.name@local") {
		t.Errorf("missing warning: %s", s.Warning)
	}
}

func TestCodexRevisionAbsoluteHome(t *testing.T) {
	home := workerConfig(t)
	t.Chdir(home)
	e := newEnv(t)
	o := revisionOpts(t, e, ".")
	s, err := Spawn(ctxBG, e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := ReadInfo(e.runFolder(s.Run))
	if info.CodexHome != home {
		t.Errorf("codex_home=%q want %q", info.CodexHome, home)
	}
}

func TestCodexRevisionContainerNames(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex, Container: true, Plugins: []string{"remote"}, MCP: []string{"remote-server"}, ReadCodexConfig: func() (codexInventory, error) { return codexInventory{}, errors.New("read host inventory") }}
	if err := o.codexLayer(); err != nil {
		t.Error(err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	writeJSON(t, path, "[plugins.\"remote@market\"]\nenabled=false\n[mcp_servers.remote-server]\ncommand='true'\n")
	if _, err := WriteContainerCodexLayer(path, `{"plugins":["wipnote@wipnote","remote"],"mcp":["remote-server"]}`, "", nil); err != nil {
		t.Error(err)
	}
}

func TestCodexRevisionReview(t *testing.T) {
	for _, add := range []SpawnOptions{{Plugins: []string{"extra"}}, {MCP: []string{"docs"}}} {
		for _, resumed := range []bool{false, true} {
			o := add
			o.Harness = HarnessCodex
			if resumed {
				if err := inheritSetup(&o, Info{Setup: Setup{Profile: "review"}, Flags: []string{"--sandbox", "read-only"}}); err != nil {
					t.Fatal(err)
				}
			} else {
				o.Profile = "review"
			}
			err := harnessFlags(ctxBG, &o)
			if err == nil || !strings.Contains(err.Error(), "--profile standard") || !strings.Contains(err.Error(), "write") {
				t.Errorf("review resumed=%t plugins=%v mcp=%v: %v", resumed, o.Plugins, o.MCP, err)
			}
		}
	}
	if err := (SpawnOptions{Container: true, CodexOptIn: true, Profile: "review"}).CheckContainerHarness(HarnessCodex); err == nil {
		t.Error("container review accepted")
	}
}

func TestCodexRevisionTrust(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex}
	if err := inheritSetup(&o, Info{Flags: []string{"--dangerously-bypass-hook-trust"}}); err == nil {
		t.Fatal("inherited hook bypass")
	}
}

func TestCodexRevisionFull(t *testing.T) {
	for _, o := range []SpawnOptions{{Plugins: []string{"extra"}}, {MCP: []string{"docs"}}} {
		o.Harness, o.Profile = HarnessCodex, "full"
		if err := checkSetup(o); err == nil || !strings.Contains(err.Error(), "full") {
			t.Errorf("full with additions: %v", err)
		}
	}
}

func TestCodexRevisionCanonical(t *testing.T) {
	a := selectionJSON([]string{"one", "two"}, []string{"b", "a"})
	b := selectionJSON([]string{"two", "one"}, []string{"a", "b"})
	if a != b {
		t.Errorf("order changes hash input: %s vs %s", a, b)
	}
}

func TestCodexRevisionLive(t *testing.T) {
	bin := os.Getenv("WIPNOTE_TEST_CODEX_BIN")
	if bin == "" {
		t.Skip("set WIPNOTE_TEST_CODEX_BIN to run with the local CLI")
	}
	for _, level := range []string{"trusted", "untrusted"} {
		t.Run(level, func(t *testing.T) {
			home := t.TempDir()
			e := newEnv(t)
			o := revisionOpts(t, e, home)
			want := 1
			if level == "trusted" {
				o.CodexProjectDirs = trustedProject
				want = 2
			}
			writeJSON(t, filepath.Join(home, "config.toml"), "[mcp_servers.first]\ncommand='/usr/bin/true'\n[projects.'"+realPath(o.Cwd)+"']\ntrust_level='"+level+"'\n")
			writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[mcp_servers.project]\ncommand='/usr/bin/true'\n")
			s, err := Spawn(ctxBG, e.deps, o)
			if err != nil {
				t.Fatal(err)
			}
			info, _ := ReadInfo(e.runFolder(s.Run))
			info.Flags = BootArgv("wipnote", info, "")[4:]
			c := exec.Command(bin, append(info.Flags, "mcp", "list")...)
			c.Dir = o.Cwd
			c.Env = []string{"CODEX_HOME=" + home, "HOME=" + home, "PATH=/usr/bin:/bin"}
			out, err := c.CombinedOutput()
			t.Logf("%q\n%s", info.Flags, out)
			if err != nil || strings.Count(string(out), "disabled") != want {
				t.Fatalf("expected %d disabled servers: %v", want, err)
			}
		})
	}
}

func TestCodexRevisionContainerSandbox(t *testing.T) {
	args := containerArgv(Info{Harness: HarnessCodex, Flags: []string{"--sandbox", "workspace-write"}}, "")
	if strings.Count(strings.Join(args, " "), "--sandbox") != 1 || argAfter(args, "--sandbox") != "danger-full-access" {
		t.Errorf("sandbox conflict %q", args)
	}
}

func TestCodexRevisionProfileList(t *testing.T) {
	err := checkSetup(SpawnOptions{Harness: HarnessCodex, Profile: "bad"})
	if err == nil || !strings.Contains(err.Error(), "standard, review, full") {
		t.Errorf("wrong profile list %v", err)
	}
}

func TestCodexRevisionFullResumeRefresh(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex, ReadCodexConfig: CodexConfigReader(filepath.Join(workerConfig(t), "config.toml"))}
	old := Info{Setup: Setup{Profile: "full", Plugins: []string{"removed@local"}}}
	if err := inheritSetup(&o, old); err != nil {
		t.Fatal(err)
	}
	if err := o.codexLayer(); err != nil {
		t.Errorf("full resume validated stale choices: %v", err)
	}
}

func TestCodexRevisionHostBootScrubsContainer(t *testing.T) {
	env := BootEnv([]string{"WIPNOTE_DELEGATE_PLACE=container", "WIPNOTE_CODEX_WORKER_SELECTION={}"}, "dlg-1234567890ab", "")
	if slices.Contains(env, "WIPNOTE_DELEGATE_PLACE=container") || slices.Contains(env, "WIPNOTE_CODEX_WORKER_SELECTION={}") {
		t.Errorf("host still looks like container %v", env)
	}
}

func TestWorkerFeatureFlags(t *testing.T) {
	for _, flags := range [][]string{
		{"--disable", "hooks"}, {"--disable=plugins"}, {"--disable", "codex_hooks"},
		{"-c", "features.hooks=false"}, {"-cfeatures.plugins=false"}, {"-c=features.codex_hooks=false"},
		{"--config", " features.plugins = false "}, {"--config=features.hooks=false"},
		{"-c", "features={plugins=false}"}, {"-c", "features.hooks=false # off"},
	} {
		if err := checkExtra(SpawnOptions{Harness: HarnessCodex, Extra: flags}); !errors.Is(err, ErrBadFlag) {
			t.Errorf("accepted %q", flags)
		}
	}
	o := SpawnOptions{Harness: HarnessCodex, Flags: []string{"--disable", "plugins"}, inherited: true}
	if err := harnessFlags(ctxBG, &o); !errors.Is(err, ErrBadFlag) {
		t.Errorf("inherited disable: %v", err)
	}
	for _, flags := range [][]string{{"--disable", "shell_tool"}, {"-c", "features.hooks=true"}, {"-c", "features={plugins=true}"}} {
		if err := checkExtra(SpawnOptions{Harness: HarnessCodex, Extra: flags}); err != nil {
			t.Error(err)
		}
	}
}

func TestWorkerFullLayers(t *testing.T) {
	e := newEnv(t)
	o := revisionOpts(t, e, workerConfig(t))
	o.Profile = ProfileFull
	o.CodexProjectDirs = trustedProject
	writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[mcp_servers.chat]\nenabled=false\n[mcp_servers.project]\ncommand='true'\n")
	s, err := Spawn(ctxBG, e.deps, o)
	if err != nil || strings.Join(s.MCP, ",") != "project" {
		t.Errorf("full servers %v, %v", s.MCP, err)
	}
}

func TestWorkerSystemLayer(t *testing.T) {
	home := workerConfig(t)
	system := filepath.Join(t.TempDir(), "config.toml")
	writeJSON(t, system, "[mcp_servers.central]\ncommand='private-command'\n[plugins.'central@local']\nenabled=true\n")
	o := revisionOpts(t, newEnv(t), home)
	o.CodexSystemConfig = system
	if err := o.codexLayer(); err != nil {
		t.Fatal(err)
	}
	layer, err := readCodexInventory(filepath.Join(home, argAfter(o.Flags, "--profile")+".config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, toggle := range map[string]codexToggle{"server": layer.MCP["central"], "plugin": layer.Plugins["central@local"]} {
		if toggle.Enabled == nil || *toggle.Enabled {
			t.Errorf("missing disabled system %s", name)
		}
	}
}

func TestCodexRawEffortSurvivesRebuild(t *testing.T) {
	first := SpawnOptions{Harness: HarnessCodex, Effort: "low"}
	if err := harnessFlags(ctxBG, &first); err != nil {
		t.Fatal(err)
	}
	want := []string{"-c", `model_reasoning_effort="high"`}
	info := runInfo(first)
	for i, o := range []SpawnOptions{{Extra: want}, {MCP: []string{"docs"}}} {
		o.Harness = HarnessCodex
		if err := inheritSetup(&o, info); err != nil {
			t.Fatal(err)
		}
		if err := harnessFlags(ctxBG, &o); err != nil {
			t.Fatal(err)
		}
		info = runInfo(o)
		if info.Setup.Effort != "high" || !slices.Equal(info.Flags, want) {
			t.Errorf("resume %d: effort=%s flags=%q", i+1, info.Setup.Effort, info.Flags)
		}
	}
}

func TestCodexReviewRefusesUnsafeProject(t *testing.T) {
	for _, resumed := range []bool{false, true} {
		e := newEnv(t)
		o := revisionOpts(t, e, workerConfig(t))
		o.Profile, o.CodexProjectDirs = "review", trustedProject
		if resumed {
			stoppedWorker(t, e, o, "sid-a")
		}
		writeJSON(t, filepath.Join(o.Cwd, ".codex", "config.toml"), "[plugins.'dot.name@local']\nenabled=true\n[mcp_servers.'x=y']\nenabled=true")
		before := resumeSnapshot(t, e)
		var err error
		if resumed {
			next := e.resumeOpts("w2")
			next.Brief = ""
			next.ReadCodexConfig, next.CodexProjectDirs = o.ReadCodexConfig, trustedProject
			_, err = Resume(ctxBG, e.deps, next, "w1")
		} else {
			_, err = Spawn(ctxBG, e.deps, o)
		}
		for _, part := range []string{"dot.name@local", "x=y", "rename", "--profile standard"} {
			if err == nil || !strings.Contains(err.Error(), part) {
				t.Errorf("resumed=%v: want refusal naming %s, got %v", resumed, part, err)
				break
			}
		}
		if resumeSnapshot(t, e) != before {
			t.Errorf("resumed=%v: started a worker", resumed)
		}
	}
}
