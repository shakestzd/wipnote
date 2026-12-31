package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
)

// pluginsPage is where a claude.ai account enables plugins; cloud threads
// load the plugins enabled there.
const pluginsPage = "claude.ai/customize/plugins"

// doctorProjectThreadLong is `wipnote doctor --project-thread`'s help.
const doctorProjectThreadLong = `A Claude project cloud thread loads a repository's CLAUDE.md files, rules,
skills, agents and commands, with some exceptions. It does not load .mcp.json
servers, or the hooks, permission rules and env of .claude/settings.json.
wipnote needs four parts in a thread:

  binary  wipnote on PATH, installed by the cloud environment's setup script
          (scripts/cloud-env-setup.sh)
  plugin  the wipnote plugin, enabled at ` + pluginsPage + `
  hooks   the plugin's hooks having run in this session
  rules   CLAUDE.md, .claude/CLAUDE.md or a .claude/rules/*.md that names wipnote

--project-thread checks each part and names the fix for each missing one.
Exits non-zero when a part is missing. It only reads; it changes nothing.
See docs/guides/claude-projects.md.

Other doctors: wipnote launcher doctor (worktrees, git state) and
wipnote delegate doctor (codex, bwrap, devcontainer).`

// doctorCmd is `wipnote doctor` (plan-28b4a7f6 slice 23). Only
// --project-thread exists today; the flag is the caller saying "this is a
// project thread", so the doctor never guesses where it runs (safest
// default: no detection heuristics).
func doctorCmd() *cobra.Command {
	var projectThread, processes, restartAll bool
	cmd := &cobra.Command{
		Use:   "doctor (--project-thread | --processes [--restart-all])",
		Short: "Check a Claude project thread, or this project's wipnote background processes",
		Long:  doctorProjectThreadLong + "\n\n" + doctorProcessesLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if processes || restartAll {
				return runDoctorProcesses(cmd.Context(), cmd.OutOrStdout(), restartAll)
			}
			if !projectThread {
				return errors.New("pass --project-thread or --processes [--restart-all] (see also: wipnote launcher doctor, wipnote delegate doctor)")
			}
			checks := projectThreadChecks(liveProjectThreadProbe())
			if n := codex.WriteChecks(cmd.OutOrStdout(), checks); n > 0 {
				return fmt.Errorf("doctor --project-thread: %d part(s) missing", n)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&projectThread, "project-thread", false, "check the parts a Claude project thread needs (binary, plugin, hooks, rules)")
	cmd.Flags().BoolVar(&processes, "processes", false, "list and probe this project's wipnote background processes (writer daemon, otel-collect); report only")
	cmd.Flags().BoolVar(&restartAll, "restart-all", false, "with --processes: stop hung or orphaned background processes (SIGTERM, then SIGKILL) and restart the writer")
	cmd.MarkFlagsMutuallyExclusive("project-thread", "processes")
	cmd.MarkFlagsMutuallyExclusive("project-thread", "restart-all")
	return cmd
}

// projectThreadProbe is what the project-thread checks read; tests fill it.
type projectThreadProbe struct {
	LookPath      func(string) (string, error)
	Getenv        func(string) string
	Home          string
	ProjectDir    string
	NativeSession string // the harness's own session id, "" when unknown
}

// liveProjectThreadProbe reads this process's PATH, environment, HOME and
// project root.
func liveProjectThreadProbe() projectThreadProbe {
	home, _ := os.UserHomeDir()
	return projectThreadProbe{
		LookPath: exec.LookPath, Getenv: os.Getenv, Home: home,
		ProjectDir: projectThreadRoot(), NativeSession: agent.HarnessNativeEnvSessionID(),
	}
}

// projectThreadRoot is the wipnote project root, else the git top level,
// else the working directory: the rules check needs a directory even in a
// repo that has no .wipnote/ yet.
func projectThreadRoot() string {
	if dir, err := findExistingWipnoteDir(); err == nil {
		return filepath.Dir(dir)
	}
	if top, err := paths.GitTopLevel("."); err == nil {
		return top
	}
	cwd, _ := os.Getwd()
	return cwd
}

// projectThreadChecks runs the four checks in a fixed order.
func projectThreadChecks(p projectThreadProbe) []codex.Check {
	hooksRan := threadHooksRan(p)
	return []codex.Check{binaryCheck(p), pluginCheck(p, hooksRan), hooksCheck(p, hooksRan), rulesCheck(paths.CodeRoot(p.ProjectDir))}
}

func binaryCheck(p projectThreadProbe) codex.Check {
	path, err := p.LookPath("wipnote")
	if err != nil {
		return codex.Check{Name: "binary", Status: codex.CheckFail, Detail: "wipnote is not on PATH\n" +
			"fix: add scripts/cloud-env-setup.sh to the cloud environment's setup script " +
			"(it installs a pinned release into ~/.local/bin; set WIPNOTE_BIN_DIR to a directory on PATH if that one is not)"}
	}
	return codex.Check{Name: "binary", Status: codex.CheckPass, Detail: path}
}

// pluginCheck passes when Claude Code loaded the plugin (CLAUDE_PLUGIN_ROOT),
// installed and enabled it, or synced it from claude.ai and left it on, or
// when its hooks ran (in a thread they come only from the plugin).
func pluginCheck(p projectThreadProbe, hooksRan bool) codex.Check {
	c := codex.Check{Name: "plugin", Status: codex.CheckPass}
	if root := p.Getenv("CLAUDE_PLUGIN_ROOT"); root != "" && isWipnotePluginDir(root) {
		c.Detail = root
		return c
	}
	if dir := enabledWipnotePlugin(p); dir != "" {
		c.Detail = dir
		return c
	}
	if hooksRan {
		c.Detail = "not found on disk, but its hooks ran in this session"
		return c
	}
	c.Status = codex.CheckFail
	c.Detail = "the wipnote plugin is not installed and enabled\n" +
		"fix: enable the wipnote plugin for your claude.ai account at " + pluginsPage
	return c
}

func hooksCheck(p projectThreadProbe, ran bool) codex.Check {
	if ran {
		return codex.Check{Name: "hooks", Status: codex.CheckPass, Detail: "the SessionStart hook ran in this session"}
	}
	if p.NativeSession == "" {
		return codex.Check{Name: "hooks", Status: codex.CheckWarn, Detail: "cannot tell whether the hooks ran: Claude Code gave this shell no session id\n" +
			"fix: run this command from Claude Code's Bash tool"}
	}
	return codex.Check{Name: "hooks", Status: codex.CheckFail, Detail: "no wipnote hook is recorded for this session " +
		"(.wipnote/.active-session does not name it)\nfix: enable the wipnote plugin at " + pluginsPage + " and start a new thread; " +
		"repo hooks in .claude/settings.json do not load in a project thread. " +
		"delegate run, wait and result still work without hooks"}
}

// threadHooksRan reports whether wipnote's SessionStart hook ran for this
// session. Safest default: only SessionStart counts (every other hook
// relies on it), proven by its entry in .wipnote/.active-session that names
// this Claude session. An entry without the claude tag does not count, because
// any wipnote command writes one. Neither does WIPNOTE_SESSION_ID: a child
// inherits it, and any wipnote command sets it for the programs it starts.
func threadHooksRan(p projectThreadProbe) bool {
	as := hooks.ReadActiveSession(p.ProjectDir)
	return p.NativeSession != "" && as != nil && as.SessionID == p.NativeSession && as.Harness == agent.HarnessClaude
}

// pluginSearchDepth bounds the walk under ~/.claude/plugins: an installed
// plugin sits a few levels down (cache/<marketplace>/<name>/<version>).
const pluginSearchDepth = 6

// findWipnotePlugin returns the first directory under root holding a
// .claude-plugin/plugin.json named wipnote, or "".
func findWipnotePlugin(root string) string {
	found := ""
	base := strings.Count(filepath.Clean(root), string(filepath.Separator))
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if strings.Count(path, string(filepath.Separator))-base > pluginSearchDepth {
			return fs.SkipDir
		}
		if isWipnotePluginDir(path) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func isWipnotePluginDir(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if err != nil {
		return false
	}
	var m struct {
		Name string `json:"name"`
	}
	return json.Unmarshal(b, &m) == nil && m.Name == "wipnote"
}

// rulesCheck passes when a file a thread loads names wipnote. @imports
// are not followed (safest default: only what the thread reads directly).
func rulesCheck(projectDir string) codex.Check {
	for _, f := range threadInstructionFiles(projectDir) {
		b, err := os.ReadFile(f)
		if err != nil || !strings.Contains(strings.ToLower(string(b)), "wipnote") {
			continue
		}
		rel, _ := filepath.Rel(projectDir, f)
		if strings.HasPrefix(filepath.ToSlash(rel), ".claude/rules/") && hasRulePaths(string(b)) {
			continue
		}
		return codex.Check{Name: "rules", Status: codex.CheckPass, Detail: rel + " names wipnote"}
	}
	return codex.Check{Name: "rules", Status: codex.CheckFail, Detail: "no CLAUDE.md, .claude/CLAUDE.md or .claude/rules/**/*.md names wipnote\n" +
		"fix: add a rule such as .claude/rules/wipnote.md (text in docs/guides/claude-projects.md) and commit it; " +
		"for plan context also paste `wipnote plan project-instructions <plan>` into Project settings > General > Project instructions"}
}

// Rules with paths load only when Claude works on matching files.
func hasRulePaths(text string) bool {
	header, ok := strings.CutPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "---\n")
	if !ok {
		return false
	}
	header, _, closed := strings.Cut(header, "\n---")
	var fields map[string]any
	if !closed || yaml.Unmarshal([]byte(header), &fields) != nil {
		return false
	}
	_, scoped := fields["paths"]
	return scoped
}

// threadInstructionFiles lists the files a project thread loads, in order.
// Claude Code discovers .claude/rules/**/*.md recursively
// (code.claude.com/docs/en/memory, checked 2026-10-28); symlinked
// directories are not followed here.
func threadInstructionFiles(projectDir string) []string {
	files := []string{filepath.Join(projectDir, "CLAUDE.md"), filepath.Join(projectDir, ".claude", "CLAUDE.md")}
	_ = filepath.WalkDir(filepath.Join(projectDir, ".claude", "rules"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
			files = append(files, path)
		}
		return nil
	})
	return files
}
