package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/config"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/spf13/cobra"
)

const configLong = `Read, version and change the settings files of Claude Code: settings, MCP
servers, instructions, rules, skills, agents and commands of the user and of
the current project. Hook scripts are listed only: their content is never shown
or stored.

A value is shown and stored only when its key is known to be safe. Every other
key keeps its name, its type and its count. Values of env and headers are never
shown or stored. A command line is hidden whole, and the
arguments of a permission rule unless they are a few plain words.

A text file with a credential, a variable that a shell command sets, a private
path or the user name in it is not shown or stored, and the message names the
line. A private path is one below a folder with a person's files, such as
/Users, /home, /Volumes, /mnt, /media, /private or a Windows profile, outside
the project. Upper and lower case count as the same.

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
swap two files in one step. Settings are read from ~/.claude, also when
CLAUDE_CONFIG_DIR names another folder. The writer that list and why name is
the usual one for the file, not a proof of who wrote a value.`

func configCmd() *cobra.Command {
	root := &cobra.Command{Use: "config", Hidden: true, Short: "Read, version and change Claude Code settings", Long: configLong}
	root.PersistentFlags().Bool("json", false, "Print JSON (list, show and why)")
	add := func(use, short string, args cobra.PositionalArgs, run configRun) *cobra.Command {
		cmd := &cobra.Command{Use: use, Short: short, Args: args, SilenceUsage: true, RunE: run.withConfig}
		root.AddCommand(cmd)
		return cmd
	}
	add("list", "List the settings files and what writes them", cobra.NoArgs, configList)
	add("show <path>", "Show a settings file with the unsafe values hidden", cobra.ExactArgs(1), configShow)
	add("why <tool>", "Explain which rule in which file denies a tool", cobra.ExactArgs(1), configWhy)
	addConfigVersions(add)
	addConfigWrites(add)
	return root
}

// configRun returns the text to print, also beside an error.
type configRun func(cmd *cobra.Command, c config.Config, args []string) (string, error)

func (run configRun) withConfig(cmd *cobra.Command, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	project, err := configProjectDir()
	if err != nil {
		return err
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

// configProjectDir is the code root that the shared resolver finds. Config
// also works in a folder without a wipnote store, which --project-dir may name.
func configProjectDir() (string, error) {
	owner, err := paths.ResolveProjectDir(paths.ProjectDirOptions{ExplicitDir: projectDirFlag})
	if err != nil {
		info, statErr := os.Stat(projectDirFlag)
		if statErr != nil || !info.IsDir() || paths.IsExternalStore(projectDirFlag) {
			return "", err
		}
		owner = projectDirFlag
	}
	return filepath.Abs(paths.CodeRoot(owner))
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
	if err == nil && asJSON(cmd) && !json.Valid(data) {
		return jsonText(string(data))
	}
	return string(data), err
}

func configWhy(cmd *cobra.Command, c config.Config, args []string) (string, error) {
	why, err := c.Why(args[0])
	if err != nil {
		return "", err
	}
	if asJSON(cmd) {
		return jsonText(why)
	}
	var out strings.Builder
	switch {
	case why.Denied:
		fmt.Fprintf(&out, "%s is denied.\n", why.Tool)
	case why.Limited:
		fmt.Fprintf(&out, "%s is denied for some arguments only.\n", why.Tool)
	default:
		fmt.Fprintf(&out, "%s is not denied.\n", why.Tool)
	}
	for _, m := range why.Matches {
		fmt.Fprintf(&out, "%s\tpermissions.%s\trule %d\t%s\t%s\n", m.Path, m.List, m.Position, cmp.Or(m.Rule, "hidden arguments"), m.Writer)
	}
	if why.Restore != "" {
		out.WriteString(why.Restore + "\n")
	}
	return out.String(), nil
}
