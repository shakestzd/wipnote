package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

func TestWhy(t *testing.T) {
	c := newConfig(t)
	fixture(t, c.home.given, ".claude/settings.json", `{"permissions":{"allow":["mcp__a__b","mcp__art__put","mcp__art__put_extra"],"deny":["Bash(git push *)","Bash(curl -u a:CANARY *)","Read(*)","Edit(!sample.env)","WebFetch()","WebFetch(!x)","mcp__c__d"]}}`)
	path := fixture(t, c.project.given, ".claude/settings.local.json", `{"permissions":{"deny":["mcp__art__*"],"ask":["mcp__arts__*"]}}`)
	const every, some = claudesettings.DeniesAll, claudesettings.DeniesSome
	for tool, want := range map[string][]claudesettings.Effect{
		"mcp__art__put": {claudesettings.Allows, every}, "mcp__c__d__e": {every}, "Bash": {some, some}, "Read": {some}, "Write": {}, "Edit": {claudesettings.Exempts}, "WebFetch": {every, some},
	} {
		got, err := c.Why(tool)
		if err != nil || !slices.Equal(effects(got), want) {
			t.Errorf("%s: %+v %v", tool, got, err)
		}
		if strings.Contains(fmt.Sprint(got), "CANARY") {
			t.Error("the explanation holds a secret")
		}
	}
	if got, _ := c.Why("mcp__art__put"); len(got.Matches) != 2 || got.Matches[1].Path != path {
		t.Errorf("%+v", got.Matches)
	}
}

func effects(e Explanation) []claudesettings.Effect {
	list := make([]claudesettings.Effect, len(e.Matches))
	for i, m := range e.Matches {
		list[i] = m.Effect
	}
	return list
}

// A rule has the form that Show gives it, in every scope.
func TestWhyShowsARuleLikeShow(t *testing.T) {
	c := newConfig(t)
	rules := `["Write","Bash(x --key CANARY)","Read(` + c.project.given + `/src/**)","Read(/home/ann/**)","Edit(~/work/**)"]`
	for _, path := range []string{
		fixture(t, c.project.given, claudesettings.File, `{"permissions":{"deny":`+rules+`}}`),
		fixture(t, c.home.given, claudesettings.File, `{"permissions":{"deny":`+rules+`}}`),
	} {
		var body struct{ Permissions struct{ Deny []string } }
		data, err := c.Show(path)
		if err != nil || json.Unmarshal(data, &body) != nil {
			t.Fatal(string(data), err)
		}
		found := 0
		for _, tool := range []string{"Write", "Bash", "Read", "Edit"} {
			got, err := c.Why(tool)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range got.Matches {
				if m.Path == path {
					found++
					if want := body.Permissions.Deny[m.Position-1]; m.Rule != want {
						t.Errorf("%s: why has %q, show has %q", path, m.Rule, want)
					}
				}
			}
		}
		if found != 5 {
			t.Errorf("%s: %d of 5 rules", path, found)
		}
	}
}

func TestWhyHidesARuleWithAMark(t *testing.T) {
	c := newConfig(t)
	fixture(t, c.project.given, claudesettings.File, `{"permissions":{"deny":["Read(<wipnote:project>/Users/ann/x)"]}}`)
	if got, err := c.Why("Read"); err != nil || len(got.Matches) != 1 || strings.Contains(got.Matches[0].Rule, "ann") {
		t.Errorf("%+v %v", got, err)
	}
}

// Why reads the same table of keys as Show.
func TestWhyFollowsTheTableOfKeys(t *testing.T) {
	permissions := safeKeys["settings"].fields["permissions"].fields
	permissions["later"] = each(list, rule{how: permission})
	t.Cleanup(func() { delete(permissions, "later") })
	c := newConfig(t)
	fixture(t, c.project.given, ".claude/settings.json", `{"permissions":{"later":["Read"]}}`)
	if got, err := c.Why("Read"); err != nil || len(got.Matches) != 1 || got.Matches[0].List != "later" {
		t.Errorf("%+v %v", got, err)
	}
}

func denies(t *testing.T, c Config, tool, launch, path string) {
	t.Helper()
	got, err := c.Why(tool, launch)
	if err != nil || !slices.Equal(effects(got), []claudesettings.Effect{claudesettings.DeniesAll}) || got.Matches[0].Path != path {
		t.Errorf("want the rule in %s, got %+v %v", path, got, err)
	}
}

func TestWhyReadsTheFilesClaudeCodeReads(t *testing.T) {
	const deny = `{"permissions":{"deny":["Read"]}}`
	t.Run("managed", func(t *testing.T) {
		c := newConfig(t)
		denies(t, c, "Read", "", fixture(t, filepath.Dir(claudesettings.ManagedPath), "managed-settings.json", deny))
	})
	t.Run("managed folder", func(t *testing.T) {
		c := newConfig(t)
		dir := filepath.Dir(claudesettings.ManagedPath)
		denies(t, c, "Read", "", fixture(t, dir, "managed-settings.d/20-b.json", deny))
		if got, err := c.Why("Read"); err != nil || !got.Matches[0].Managed {
			t.Errorf("%+v %v", got, err)
		}
	})
	t.Run("config folder", func(t *testing.T) {
		home, project := homes(t)
		dir := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		fixture(t, home, ".claude/settings.json", `{"permissions":{"deny":["Read","Write"]}}`)
		path := fixture(t, dir, "settings.json", deny)
		c, err := New(home, project)
		if err != nil {
			t.Fatal(err)
		}
		denies(t, c, "Read", "", path)
		if got, err := c.Why("Write"); err != nil || len(got.Matches) != 0 {
			t.Errorf("a file that Claude Code does not read: %+v %v", got, err)
		}
	})
	t.Run("launch project", func(t *testing.T) {
		c := newConfig(t)
		launch := t.TempDir()
		path := fixture(t, launch, ".claude/settings.json", deny)
		denies(t, c, "Read", launch, path)
		t.Setenv("CLAUDE_PROJECT_DIR", launch)
		if got, err := c.Why("Read"); err != nil || len(got.Matches) != 0 {
			t.Errorf("read a project that nobody named: %+v %v", got, err)
		}
	})
	t.Run("the project by another name", func(t *testing.T) {
		c := newConfig(t)
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(c.project.given, link); err != nil {
			t.Fatal(err)
		}
		denies(t, c, "Read", link, fixture(t, c.project.given, ".claude/settings.json", deny))
	})
}

func TestWhyRefusesAMalformedValue(t *testing.T) {
	for _, body := range []string{
		`[]`, `null`, `"deny"`, `{"permissions":null}`, `{"permissions":[]}`, `{"permissions":{"deny":null}}`, `{"permissions":{"deny":"Read"}}`,
		`{"permissions":{"deny":["Write","Read("]}}`, `{"permissions":{"ask":[""]}}`, `{"permissions":{"deny":[1]}}`, `{"permissions":{"allow":null}}`, `{`, ``,
	} {
		c := newConfig(t)
		path := fixture(t, c.project.given, ".claude/settings.json", body)
		if got, err := c.Why("Read"); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: %+v %v", body, got, err)
		}
	}
	for _, body := range []string{`{}`, `{"permissions":{}}`, `{"permissions":{"deny":[]}}`, `{"permissions":{"defaultMode":["Read"]}}`} {
		c := newConfig(t)
		fixture(t, c.project.given, ".claude/settings.json", body)
		if _, err := c.Why("Read"); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestWhyListsTheFilesItChecked(t *testing.T) {
	c := newConfig(t)
	if got, err := c.Why("Read"); err != nil || got.Checked == nil || len(got.Checked) != 0 {
		t.Errorf("no file: %+v %v", got, err)
	}
	want := []string{
		fixture(t, c.home.given, ".claude/settings.json", `{}`),
		fixture(t, c.project.given, ".claude/settings.local.json", `{}`),
	}
	if got, err := c.Why("Read"); err != nil || !slices.Equal(got.Checked, want) {
		t.Errorf("got %+v %v, want %q", got, err, want)
	}
}

// A folder that list cannot read and a broken repository are no part of the answer.
func TestWhyReadsSettingsOnly(t *testing.T) {
	c := newConfig(t)
	fixture(t, c.project.given, ".claude/.git", "gitdir: /nowhere\n")
	fixture(t, c.project.given, ".claude/rules", "a file in place of a folder")
	fixture(t, c.project.given, ".mcp.json", "{")
	path := fixture(t, c.project.given, ".claude/settings.json", `{"permissions":{"deny":["Read"]}}`)
	if _, err := c.List(); err == nil {
		t.Error("the fixture does not stop the search for all files")
	}
	denies(t, c, "Read", "", path)
}
