package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

const startupCfg = `{"launch":{"claude":{"startup":{
	"denyMcpServers":["claude.ai Gmail"],
	"disablePlugins":["warp@warp"],
	"disallowedTools":["WebSearch","mcp__x__y"],
	"skillListingFraction":0.003}}}}`

const startupSettings = `{"deniedMcpServers":[{"serverName":"claude.ai Gmail"}],"enabledPlugins":{"warp@warp":false},"skillListingBudgetFraction":0.003}`

func TestStartupLoadFlags(t *testing.T) {
	cfg := writeCfg(t, startupCfg)
	const deny = "--disallowedTools=WebSearch,mcp__x__y"
	for name, c := range map[string]struct{ extra, want []string }{
		"before the prompt":       {[]string{"do it"}, []string{"--settings", startupSettings, deny, "do it"}},
		"caller settings win":     {[]string{"--settings", "{}"}, []string{"--settings", "{}"}},
		"headless":                {[]string{"-p", "hi"}, []string{"--settings", startupSettings, deny, "-p", "hi"}},
		"caller tools win":        {[]string{"--disallowed-tools=Bash"}, []string{"--settings", startupSettings, "--disallowed-tools=Bash"}},
		"flag after -- is a word": {[]string{"--", "--settings"}, []string{"--settings", startupSettings, deny, "--", "--settings"}},
	} {
		var warn bytes.Buffer
		if got := withStartupLoad(c.extra, noEnv, cfg, &warn); !slices.Equal(got, c.want) || warn.Len() != 0 {
			t.Errorf("%s: got %q warn %q", name, got, warn.String())
		}
	}
}

func TestStartupLoadAddsNothing(t *testing.T) {
	extra := []string{"--x"}
	for name, cfg := range map[string]string{
		"no file": "", "no key": writeCfg(t, `{}`), "empty": writeCfg(t, `{"launch":{"claude":{"startup":{}}}}`),
	} {
		var warn bytes.Buffer
		if got := withStartupLoad(extra, noEnv, cfg, &warn); !slices.Equal(got, extra) || warn.Len() != 0 {
			t.Errorf("%s: got %q warn %q", name, got, warn.String())
		}
	}
	if got := withStartupLoad(extra, envWith(fullStartupEnv), writeCfg(t, startupCfg), &bytes.Buffer{}); !slices.Equal(got, extra) {
		t.Errorf("%s=1: got %q", fullStartupEnv, got)
	}
}

func TestStartupLoadInvalidWarnsOnceAndTrimsNothing(t *testing.T) {
	for _, v := range []string{`{"denyMcpServer":["a"]}`, `{"disablePlugins":"a"}`, `{"skillListingFraction":3}`,
		`{"skillListingFraction":0}`, `{"disallowedTools":[" "]}`, `{"denyMcpServers":[null]}`,
		`{"denyMcpServers":null,"disallowedTools":["X"]}`, `{"denyMcpServers":["claude.ai Gmail "]}`, `null`, `[]`, `{not json`} {
		var warn bytes.Buffer
		got := withStartupLoad(nil, noEnv, writeCfg(t, `{"launch":{"claude":{"startup":`+v+`}}}`), &warn)
		if len(got) != 0 || strings.Count(warn.String(), "\n") != 1 {
			t.Errorf("%s: got %q warn %q", v, got, warn.String())
		}
	}
}

// A lean worker without Bash cannot run wipnote delegate reply.
func TestStartupLoadLeavesLeanWorkersAlone(t *testing.T) {
	lean := session.LeanFlags(nil, session.LeanSpec{})
	got := withStartupLoad(lean, noEnv, writeCfg(t, startupCfg), &bytes.Buffer{})
	if !slices.Equal(got, lean) {
		t.Errorf("got %q, want %q", got, lean)
	}
}

// A full-profile worker passes no --settings of its own.
func TestStartupLoadLeavesFullWorkersTheirTools(t *testing.T) {
	var warn bytes.Buffer
	got := withStartupLoad(nil, envWith(session.RunEnv), writeCfg(t, startupCfg), &warn)
	if want := []string{"--settings", startupSettings}; !slices.Equal(got, want) || warn.Len() != 0 {
		t.Errorf("got %q warn %q, want %q", got, warn.String(), want)
	}
}

// Runs the real launcher with a stub claude that records its argv and env.
func TestLaunchClaudeAppliesStartupLoad(t *testing.T) {
	launch := func(t *testing.T, full string) string {
		root := launchFixture(t)
		cfg := filepath.Join(os.Getenv("HOME"), ".wipnote", "config.json")
		if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfg, []byte(startupCfg), 0o644); err != nil {
			t.Fatal(err)
		}
		bin, out := t.TempDir(), filepath.Join(t.TempDir(), "seen")
		script := "#!/bin/sh\nprintf '%s\\n' \"$@\" \"full=$" + fullStartupEnv + "\" \"hold=$" + holdConnectorsEnv + "\" >'" + out + "'\n"
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv(fullStartupEnv, full)
		if err := launchClaude(LaunchOpts{Mode: "default", ProjectRoot: root, ResumeID: "sid"}); err != nil {
			t.Fatal(err)
		}
		seen, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(seen)
	}
	t.Run("resume", func(t *testing.T) {
		seen := launch(t, "")
		workshop := `"permissions":{"additionalDirectories":["` + filepath.Join(os.Getenv("HOME"), ".wipnote", "workshop") + `"]},`
		settings := strings.Replace(startupSettings, `"skill`, workshop+`"skill`, 1)
		for _, want := range []string{"--resume\nsid\n", "--settings\n" + settings + "\n", "--disallowedTools=WebSearch,mcp__x__y\n", "hold=1\n"} {
			if !strings.Contains(seen, want) {
				t.Errorf("argv lacks %q:\n%s", want, seen)
			}
		}
	})
	t.Run("full startup covers one launch", func(t *testing.T) {
		if seen := launch(t, "1"); strings.Contains(seen, "deniedMcpServers") || strings.Contains(seen, "--disallowedTools") || !strings.Contains(seen, "full=\nhold=\n") {
			t.Errorf("startup load applied, or %s reached the session:\n%s", fullStartupEnv, seen)
		}
	})
}

func TestHoldsConnectors(t *testing.T) {
	cfg := func(startup string) string { return writeCfg(t, `{"launch":{"claude":{"startup":`+startup+`}}}`) }
	for name, c := range map[string]struct {
		extra []string
		env   func(string) string
		cfg   string
		want  bool
	}{
		"no config":        {nil, noEnv, "", true},
		"other keys set":   {nil, noEnv, writeCfg(t, startupCfg), true},
		"turned off":       {nil, noEnv, cfg(`{"holdConnectors":false}`), false},
		"bad config":       {nil, noEnv, cfg(`{"holdConnector":true}`), false},
		"full startup":     {nil, envWith(fullStartupEnv), "", false},
		"delegate worker":  {nil, envWith(session.RunEnv), "", false},
		"caller's own set": {[]string{"--settings", "{}"}, noEnv, "", false},
	} {
		if got := holdsConnectors(c.extra, c.env, c.cfg); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
