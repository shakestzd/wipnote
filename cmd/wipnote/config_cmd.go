package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
	"github.com/shakestzd/wipnote/core/config"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/spf13/cobra"
)

const configLong = `Read, version and change the settings files of Claude Code: settings, MCP
servers, instructions, rules, skills, agents and commands of the user and of
the current project. Hook scripts are listed only: their content is never shown
or stored.

In a JSON file a value is shown and stored only when its key is known to be
safe. Every other key keeps its name, its type and its count. Values of env and
headers are never shown or stored. A command line is hidden whole, and so are
the arguments of a permission rule unless they are a few plain words.

A text file with a credential, a variable that a shell command sets, a private
path or the user name in it is not shown or stored, and the message names the
line. A private path is one below a folder with a person's files, such as
/Users, /home, /Volumes, /mnt, /media, /private or a Windows profile, outside
the project. Upper and lower case count as the same. JSON inside a text file is
not checked key by key, so a value there can be shown whatever its key is.

The paths and names of the settings files are always printed as they are, by
list, by why and in messages. They can hold the user name or another private
name.

This check of free text is best effort. A secret that looks like an ordinary
word can pass, and so can a user name that is also a common word, such as dev or
admin. Read "wipnote config show" for each text file before the first save.

A rollback of a text file writes exactly the saved text, or refuses and names
the lines that were not saved or that would be lost.

A write changes one key, after a full copy of the file goes to
~/.wipnote/config-backups. That copy holds the secrets of the file. The command
prints how to undo the change. Undo refuses when the file changed since.

Two wipnote commands never write at once. When another program changes the file
before wipnote replaces it, that change stays and the command reports it. A
program that keeps the old file open and writes to it later can still lose that
one write.

Changing an existing file works on Linux and macOS only, and on a disk that can
swap two files in one step.

The user's files are in ~/.claude, or in the folder that CLAUDE_CONFIG_DIR names.
Versions and changes work only when CLAUDE_CONFIG_DIR is not set.

The writer that list names is the usual one for the file, not a proof of who
wrote a value. tracked=true means that a git repository holds the file.

why names the rules for a tool in the settings files that Claude Code reads, the
managed ones included, and what each rule alone does. "denies every use" is for a
rule such as Bash or Bash(*). What other arguments deny is not worked out. There is
no verdict for a session, because a shared project file counts only for sessions
started in its folder. When no file has a deny rule, why lists the files. It leaves
out a rule that Claude Code skips. A rule for another tool can count too: Edit rules
also cover Write, and Read rules also cover Grep, Edit and Write. Rules from a command line or a
server are in none of these files. Unlike list and show, why follows links.

The project is the root of the checkout, or the current folder outside git. why
also reads the files of the current folder, of the main checkout of a worktree
and, unless --project-dir names a project, of the one that Claude Code was
started in.`

func configCmd() *cobra.Command {
	root := &cobra.Command{Use: "config", Hidden: true, Short: "Read, version and change Claude Code settings", Long: configLong}
	root.PersistentFlags().Bool("json", false, "Print JSON (list, show and why)")
	add := func(use, short string, args cobra.PositionalArgs, run configRun) *cobra.Command {
		cmd := &cobra.Command{Use: use, Short: short, Args: args, SilenceUsage: true, RunE: run.withConfig}
		root.AddCommand(cmd)
		return cmd
	}
	add("list", "List the settings files and what usually writes them", cobra.NoArgs, configList)
	add("show <path>", "Show a settings file with the unsafe values hidden", cobra.ExactArgs(1), configShow)
	add("why <tool>", "List the permission rules that name a tool, and where they are", cobra.ExactArgs(1), configWhy)
	addConfigVersions(add)
	addConfigWrites(add)
	root.AddCommand(configPageCmd())
	return root
}

// isConfig reports a config command. The reads and the dry runs promise to change
// nothing, and no write needs the store, so none records a session or a project.
func isConfig(cmd *cobra.Command) bool {
	p := cmd.Parent()
	return p != nil && p.Name() == "config"
}

// configRun returns the text to print, also beside an error.
type configRun func(cmd *cobra.Command, c config.Config, args []string) (string, error)

func (run configRun) withConfig(cmd *cobra.Command, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	project, gitErr, err := configProjectDir()
	if err != nil {
		return err
	}
	// Without the root of the checkout only a full path is sure to name one file.
	if gitErr != nil && cmd.Name() == "show" {
		if !filepath.IsAbs(args[0]) {
			return fmt.Errorf("%w. Name the file by its full path", gitErr)
		}
	} else if gitErr != nil {
		return gitErr
	}
	c, err := config.New(home, project)
	if err != nil {
		return err
	}
	text, err := run(cmd, c, args)
	if _, printErr := fmt.Fprint(cmd.OutOrStdout(), text); err == nil {
		err = printErr
	}
	return err
}

// configStart is the folder that --project-dir names, or the current one. The flag
// may name a store of the app, which stands for its code.
func configStart() string {
	if projectDirFlag == "" {
		return "."
	}
	return paths.CodeRoot(projectDirFlag)
}

// configProjectDir is the root of the checkout, where Claude Code has its
// project settings, also for a linked worktree or a submodule. Outside a
// repository it is the current folder: a wipnote store above it or in the
// environment does not count.
// --project-dir may name a store, or a folder without one.
// With a gitErr the root is not known, and dir is only the best guess.
func configProjectDir() (dir string, gitErr, err error) {
	start, err := filepath.Abs(configStart())
	if err != nil {
		return "", nil, err
	}
	root, _, gitErr := paths.Checkout(start)
	if root != "" {
		return root, gitErr, nil
	}
	if projectDirFlag == "" {
		return start, gitErr, nil
	}
	owner, err := paths.ResolveProjectDir(paths.ProjectDirOptions{ExplicitDir: projectDirFlag})
	if err != nil {
		info, statErr := os.Stat(projectDirFlag)
		if statErr != nil || !info.IsDir() || paths.IsExternalStore(projectDirFlag) {
			return "", gitErr, err
		}
		owner = projectDirFlag
	}
	dir, err = filepath.Abs(paths.CodeRoot(owner))
	return dir, gitErr, err
}

func asJSON(cmd *cobra.Command) bool {
	on, _ := cmd.Flags().GetBool("json")
	return on
}

func jsonText(value any) (string, error) {
	out, err := json.Marshal(value)
	return string(out) + "\n", err
}

func configList(cmd *cobra.Command, c config.Config, _ []string) (string, error) {
	entries, err := c.List()
	if err != nil {
		return "", err
	}
	if asJSON(cmd) {
		return jsonText(entries)
	}
	var out strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\ttracked=%t\t%s\t%s\n", e.Path, e.Scope, e.Kind, e.Format, e.Tracked, e.Writer, e.Error)
	}
	return out.String(), nil
}

func configShow(cmd *cobra.Command, c config.Config, args []string) (string, error) {
	data, err := c.Show(args[0])
	if err == nil && asJSON(cmd) && filepath.Ext(args[0]) != ".json" {
		return jsonText(string(data))
	}
	return string(data), err
}

func configWhy(cmd *cobra.Command, c config.Config, args []string) (string, error) {
	start, err := filepath.Abs(configStart())
	if err != nil {
		return "", err
	}
	starts := []string{start}
	if projectDirFlag == "" { // the flag means that project alone
		starts = append(starts, claudesettings.LaunchDir())
	}
	why, err := c.Why(args[0], starts...)
	if err != nil {
		return "", err
	}
	if asJSON(cmd) {
		return jsonText(why)
	}
	return whyText(why), nil
}

func whyText(why config.Explanation) string {
	var out strings.Builder
	if !slices.ContainsFunc(why.Matches, func(m config.RuleMatch) bool { return m.List == "deny" && m.Effect != claudesettings.Exempts }) {
		fmt.Fprintf(&out, "%s: No deny rule found in the files checked:\n", why.Tool)
		for _, file := range why.Checked {
			out.WriteString("  " + file + fileNote(file) + "\n")
		}
		if len(why.Checked) == 0 {
			out.WriteString("  (none of the settings files exists)\n")
		}
	}
	for _, m := range why.Matches {
		fmt.Fprintf(&out, "%s\tpermissions.%s\trule %d\t%s\t%s%s\n", m.Path, m.List, m.Position, m.Rule, m.Effect, fileNote(m.Path))
	}
	for _, other := range why.AlsoCheck {
		fmt.Fprintf(&out, "%[1]s rules can also stop %[2]s. Run wipnote config why %[1]s too.\n", other, why.Tool)
	}
	return out.String()
}

func fileNote(file string) string {
	switch {
	case claudesettings.Managed(file):
		return "\tset by an administrator"
	case claudesettings.Shared(file):
		return "\tcounts for sessions started in its folder"
	}
	return ""
}
