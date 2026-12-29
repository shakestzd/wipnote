package config

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func TestConfigWhySources(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := exec.Command("git", "init", "-q", project).Run(); err != nil {
		t.Fatal(err)
	}
	fixture(t, project, ".git/info/exclude", "# added by TokenEconomizer (per-user tool deny list)\n/.claude/settings.local.json\n")
	a := fixture(t, home, ".claude/settings.json", `{"permissions":{"allow":["mcp__art__put","mcp__art__put_extra"]}}`)
	b := fixture(t, home, ".claude/settings.local.json", `{"permissions":{"ask":["mcp__art","mcp__a"]}}`)
	c := fixture(t, project, ".claude/settings.json", `{"permissions":{"ask":["mcp__art__put(path:x)","mcp__arts__*"]}}`)
	d := fixture(t, project, ".claude/settings.local.json", `{"permissions":{"deny":["mcp__art__*"]}}`)
	got, err := Why(home, project, "mcp__art__put")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{a: "allow:mcp__art__put", b: "ask:mcp__art", c: "ask:mcp__art__put(path:x)", d: "deny:mcp__art__*"}
	for _, m := range got.Matches {
		if want[m.Path] != m.List+":"+m.Rule || m.Writer == "" {
			t.Fatalf("wrong match %+v", m)
		}
		if m.Path == d && !strings.Contains(m.Writer, "TokenEconomizer") {
			t.Fatal("missing writer")
		}
		delete(want, m.Path)
	}
	if len(want) != 0 || !got.Denied || !strings.Contains(got.Restore, "/tokeneconomizer:toolprune") || strings.Contains(got.Restore, "Remove") {
		t.Fatalf("%+v", got)
	}
}

func TestConfigWhyNeeded(t *testing.T) {
	h, p, plugin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", h)
	fixture(t, h, ".claude/settings.json", `{"enabledPlugins":{"lula@test":true,"off@test":true},"permissions":{"deny":["mcp__art","Bash","Read"]}}`)
	fixture(t, p, ".claude/settings.local.json", `{"enabledPlugins":{"off@test":false}}`)
	fixture(t, h, ".claude/plugins/installed_plugins.json", fmt.Sprintf(`{"plugins":{"lula@test":[{"installPath":%q}],"off@test":[{"installPath":%q}]}}`, plugin, plugin+"/off"))
	fixture(t, plugin, "commands/luladoc-publish.md", "---\nallowed-tools: mcp__art__a, mcp__art__b mcp__art__c, mcp__art__d, Write\n---\nallowed-tools: Read")
	fixture(t, plugin, "commands/sub/run.md", "---\nallowed-tools: [Bash(git status), Write]\n---\n")
	fixture(t, plugin, "off/commands/disabled.md", "---\nallowed-tools: Read\n---\n")
	got, err := Needed(h, p)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"mcp__art__a": "luladoc-publish", "mcp__art__b": "luladoc-publish", "mcp__art__c": "luladoc-publish", "mcp__art__d": "luladoc-publish", "Bash": "run"}
	for _, r := range got {
		if !r.Denied || want[r.Tool] == "" || len(r.Commands) != 1 || !strings.HasSuffix(r.Commands[0], ":"+want[r.Tool]) {
			t.Fatalf("unexpected result %+v", r)
		}
		delete(want, r.Tool)
	}
	if len(want) > 0 {
		t.Fatalf("missing %v", want)
	}
}
