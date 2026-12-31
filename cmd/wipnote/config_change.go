package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/shakestzd/wipnote/core/config"
	"github.com/spf13/cobra"
)

type addConfigCommand func(use, short string, args cobra.PositionalArgs, run configRun) *cobra.Command

func addConfigVersions(add addConfigCommand) {
	add("save", "Save a version of the untracked settings files", cobra.NoArgs, configSave)
	add("log [path]", "List the saved versions", cobra.MaximumNArgs(1), configLog)
	add("diff <version> [version] [path]", "Compare a version with another one or with the live files", cobra.RangeArgs(1, 3),
		func(_ *cobra.Command, c config.Config, args []string) (string, error) {
			return c.Diff(args[0], args[1:]...)
		})
	rollback := add("rollback <version> <path>", "Restore a saved file; a hidden live value stays or stops it", cobra.ExactArgs(2),
		func(cmd *cobra.Command, c config.Config, args []string) (string, error) {
			done, err := c.Rollback(args[0], args[1], configAct(cmd))
			return changeText(done), err
		})
	addPreviewFlags(rollback)
}

func addPreviewFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("dry-run", false, "Preview the change without writing")
	cmd.Flags().String("preview", "", "Write only what the dry run with this name showed")
}

func configAct(cmd *cobra.Command) (act config.Act) {
	act.DryRun, _ = cmd.Flags().GetBool("dry-run")
	act.Preview, _ = cmd.Flags().GetString("preview")
	return act
}

func configSave(cmd *cobra.Command, c config.Config, _ []string) (string, error) {
	saved, err := c.Save()
	for _, reason := range saved.Skipped {
		if _, printErr := fmt.Fprintln(cmd.ErrOrStderr(), "Not saved:", reason); err == nil {
			err = printErr
		}
	}
	if err != nil {
		return "", err
	}
	if saved.Changed {
		return "Saved configuration\n", nil
	}
	return "No configuration changes\n", nil
}

func configLog(_ *cobra.Command, c config.Config, args []string) (string, error) {
	path := ""
	if len(args) > 0 {
		path = args[0]
	}
	log, err := c.Log(path)
	var out strings.Builder
	for _, v := range log {
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", v.ID, v.Time.Format("2006-01-02 15:04:05"), v.Source, v.Message)
	}
	return out.String(), err
}

// configWriteUses lists the write commands. The words after the verb fill the
// edit in this order: path, key, value. With --from, a file gives the value.
var configWriteUses = []struct {
	use, short string
	from       bool
}{
	{"set <file> <key> <json>", "Set one key", false},
	{"unset <file> <key>", "Remove one key", false},
	{"add <file> <key> <json>", "Add a value to a list", false},
	{"remove <file> <key> <json>", "Remove a value from a list", false},
	{"create <file>", "Create a rule, a skill, an agent or a command", true},
	{"replace <file>", "Replace the text of a file", true},
	{"delete <file>", "Delete a text file", false},
}

func addConfigWrites(add addConfigCommand) {
	add("undo <backup>", "Take back one change, when the file did not change since", cobra.ExactArgs(1),
		func(_ *cobra.Command, c config.Config, args []string) (string, error) {
			done, err := c.Undo(args[0])
			return changeText(done), err
		})
	for _, w := range configWriteUses {
		cmd := add(w.use, w.short, cobra.ExactArgs(strings.Count(w.use, "<")), configWrite)
		cmd.Flags().Bool("tracked", false, "Allow a change to a file that git tracks")
		addPreviewFlags(cmd)
		if w.from {
			cmd.Flags().String("from", "", "Read the content from this file in the project or the home folder")
			_ = cmd.MarkFlagRequired("from")
		}
	}
}

func configWrite(cmd *cobra.Command, c config.Config, args []string) (string, error) {
	edit := config.Edit{Verb: cmd.Name(), Act: configAct(cmd)}
	for i, field := range []*string{&edit.Path, &edit.Key, &edit.Value} {
		if i < len(args) {
			*field = args[i]
		}
	}
	edit.Tracked, _ = cmd.Flags().GetBool("tracked")
	if cmd.Flags().Lookup("from") != nil {
		edit.From, _ = cmd.Flags().GetString("from")
		if edit.From == "" {
			return "", errors.New("--from needs the name of a file")
		}
	}
	done, err := c.Write(edit)
	return changeText(done), err
}

func changeText(done config.Change) string {
	text := done.Diff
	if done.Backup != "" {
		text += "Backup: " + done.Backup + "\n"
	}
	if done.Undo != "" {
		text += "Undo: wipnote config undo " + done.Undo + "\n"
	}
	if done.Preview != "" {
		text += "Preview: " + done.Preview + "\n"
	}
	return text
}
