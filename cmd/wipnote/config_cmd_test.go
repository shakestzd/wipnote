package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// configHomes gives the test its own home and project, and starts in the project.
func configHomes(t *testing.T) (home, project string) {
	t.Helper()
	home, project = t.TempDir(), t.TempDir()
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if home == account.HomeDir {
		t.Fatal("the test must not use the real home folder")
	}
	t.Setenv("HOME", home)
	managed := claudesettings.ManagedPath
	claudesettings.ManagedPath = ""
	t.Cleanup(func() { claudesettings.ManagedPath = managed })
	for _, name := range []string{"WIPNOTE_PROJECT_DIR", "CLAUDE_PROJECT_DIR", "CLAUDE_CONFIG_DIR", "WIPNOTE_SESSION_ID"} {
		t.Setenv(name, "")
	}
	old := projectDirFlag
	projectDirFlag = ""
	t.Cleanup(func() { projectDirFlag = old })
	writeTestFile(t, filepath.Join(project, ".wipnote", "styles.css"), "")
	t.Chdir(project)
	return home, project
}

func runConfig(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, warn bytes.Buffer
	cmd := configCmd()
	cmd.SilenceErrors = true
	cmd.SetOut(&out)
	cmd.SetErr(&warn)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), warn.String(), err
}

func mustConfig(t *testing.T, args ...string) string {
	t.Helper()
	out, warn, err := runConfig(t, args...)
	if err != nil {
		t.Fatalf("config %v: %v %s", args, err, warn)
	}
	return out
}

func configContent(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConfigIsRegistered(t *testing.T) {
	if c, _, err := buildRoot().Find([]string{"config", "list"}); err != nil || c.Name() != "list" {
		t.Fatal("config list is not registered", err)
	}
}

func TestConfigReadCommands(t *testing.T) {
	home, _ := configHomes(t)
	writeTestFile(t, ".mcp.json", `{"mcpServers":{"a":{"headers":{"X":"CANARY"}}}}`)
	writeTestFile(t, "CLAUDE.md", "plain\n")
	writeTestFile(t, filepath.Join(home, ".claude/settings.json"), `{"permissions":{"deny":["Bash(git push *)","Read"]}}`)
	for _, c := range []struct{ args, want string }{
		{"list", "\tteam\t"}, {"list --json", `"kind":"mcp"`}, {"show .mcp.json", `"X": "<hidden: string>"`},
		{"show CLAUDE.md --json", `"plain\n"`}, {"why Read", "\tpermissions.deny\trule 2\tRead\tdenies every use\n"},
		{"why Bash", "\tdenies some uses\n"}, {"why Write", "No deny rule found in the files checked:\n  " + filepath.Join(home, ".claude/settings.json") + "\n"},
		{"why Write --json", `"checked":["` + filepath.Join(home, ".claude/settings.json") + `"]`}, {"why Write --json", `"matches":[],"alsoCheck":["Read","Edit"]`}, {"why NotebookEdit --json", `"alsoCheck":["Edit"]`},
		{"why Edit", "Read rules can also stop Edit. Run wipnote config why Read too.\n"}, {"why Write", "Read rules can also stop Write."},
		{"why Write", "Edit rules can also stop Write. Run wipnote config why Edit too.\n"}, {"why Grep", "why Read too.\n"},
		{"why Bash", "Edit rules can also stop Bash."}, {"why Read --json", `"alsoCheck":[]`},
		{"why mcp__workspace__bash", "Bash rules can also stop"}, {"why mcp__workspace__web_fetch", "WebFetch rules can also stop"},
	} {
		out := mustConfig(t, strings.Fields(c.args)...)
		if !strings.Contains(out, c.want) || strings.Contains(out, "CANARY") {
			t.Errorf("%s: %s", c.args, out)
		}
		if strings.HasSuffix(c.args, "--json") && !json.Valid([]byte(out)) {
			t.Errorf("%s is not JSON: %s", c.args, out)
		}
	}
}

// A stale variable from another project's shell must not choose the project.
func TestConfigIgnoresAStaleProjectVariable(t *testing.T) {
	_, project := configHomes(t)
	other := t.TempDir()
	writeTestFile(t, filepath.Join(other, ".wipnote", "styles.css"), "")
	const name = ".claude/settings.json"
	writeTestFile(t, filepath.Join(project, name), `{"model":"a"}`)
	writeTestFile(t, filepath.Join(other, name), `{"model":"b"}`)
	t.Setenv("CLAUDE_PROJECT_DIR", other)
	if out := mustConfig(t, "show", name); !strings.Contains(out, `"a"`) {
		t.Error("showed the other project", out)
	}
	projectDirFlag = other
	if out := mustConfig(t, "show", name); !strings.Contains(out, `"b"`) {
		t.Error("--project-dir was ignored", out)
	}
}

func TestConfigWorksWithoutAStore(t *testing.T) {
	configHomes(t)
	plain := t.TempDir()
	writeTestFile(t, filepath.Join(plain, "AGENTS.md"), "text\n")
	projectDirFlag = plain
	if out := mustConfig(t, "show", "AGENTS.md"); out != "text\n" {
		t.Error(out)
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestConfigReportsFailedOutput(t *testing.T) {
	configHomes(t)
	writeTestFile(t, "AGENTS.md", "text\n")
	cmd := configCmd()
	cmd.SilenceErrors = true
	cmd.SetOut(brokenOutput{})
	cmd.SetArgs([]string{"list"})
	if cmd.Execute() == nil {
		t.Error("reported success for text that nobody got")
	}
}

func TestConfigHelpAndGuideStateTheLimit(t *testing.T) {
	guide := configContent(t, filepath.Join("..", "..", "docs", "guides", "config.md"))
	for name, text := range map[string]string{"help": configLong, "guide": guide} {
		if !strings.Contains(text, "best effort") || !strings.Contains(text, "config show") {
			t.Errorf("the %s must say that the check of free text is best effort", name)
		}
		for _, limit := range []string{"JSON inside a text file", "paths and names of the", "follows links", "can hold"} {
			if !strings.Contains(strings.Join(strings.Fields(text), " "), limit) {
				t.Errorf("the %s does not say %q", name, limit)
			}
		}
	}
}

// Nearly every command records the session and the project before it runs.
func TestConfigWritesNothing(t *testing.T) {
	home, project := configHomes(t)
	t.Setenv("XDG_DATA_HOME", "") // the project registry is in the home folder then
	writeTestFile(t, filepath.Join(project, claudesettings.File), denyRead)
	files := func() (all []string) {
		for _, root := range []string{home, project} {
			if err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
				all = append(all, path)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		return all
	}
	before := files()
	for _, args := range [][]string{{"list"}, {"show", claudesettings.File}, {"show", "nosuch"}, {"why", "Read"}} {
		root := buildRoot()
		root.SetArgs(append([]string{"config"}, args...))
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		_ = root.Execute()
		if after := files(); !slices.Equal(before, after) {
			t.Fatalf("config %v wrote files: %q", args, after)
		}
	}
}

// A script needs one type for a text file, whatever is in it.
func TestConfigShowGivesATextFileAsAString(t *testing.T) {
	_, project := configHomes(t)
	path := filepath.Join(project, "CLAUDE.md")
	for _, text := range []string{"true", "123", "null", "words"} {
		writeTestFile(t, path, text)
		var got any
		if err := json.Unmarshal([]byte(mustConfig(t, "show", path, "--json")), &got); err != nil || got != text {
			t.Errorf("%q: %v %v", text, got, err)
		}
	}
}

// Other commands repair the link of a moved worktree before they start.
func TestConfigAndDoctorRepairNoWorktree(t *testing.T) {
	_, tree := configHomes(t)
	moved := t.TempDir()
	configGit(t, moved, "init", "-q")
	writeTestFile(t, filepath.Join(moved, ".git", "worktrees", filepath.Base(tree), "gitdir"), "elsewhere\n")
	const stale = "gitdir: /nowhere/.git/worktrees/x\n"
	writeTestFile(t, filepath.Join(tree, ".git"), stale)
	t.Setenv("WIPNOTE_PROJECT_DIR", moved)
	for _, argv := range [][]string{
		{"config", "list"}, {"--project-dir", tree, "config", "why", "Read"}, {"config", "show", "x", "--json"},
		{"doctor", "--project-thread"}, {"--project-dir", tree, "doctor", "--project-thread=true"},
		{"doctor", "--project-thread", "--help"},
	} {
		startRoot(argv)
		if got := configContent(t, filepath.Join(tree, ".git")); got != stale {
			t.Errorf("%v changed the link to %q", argv, got)
		}
	}
	for _, argv := range [][]string{{"status"}, {"doctor"}, {"doctor", "--project-thread=false"}} {
		writeTestFile(t, filepath.Join(tree, ".git"), stale)
		startRoot(argv)
		if configContent(t, filepath.Join(tree, ".git")) == stale {
			t.Errorf("%v must still repair the link", argv)
		}
	}
}
