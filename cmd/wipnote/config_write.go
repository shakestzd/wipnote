package main

import (
	"fmt"
	"os"
	"path/filepath"

	"strings"

	"github.com/shakestzd/wipnote/core/config"
	"github.com/spf13/cobra"
)

func configWrites() []*cobra.Command {
	var commands []*cobra.Command
	for _, use := range []string{"set <file> <key> <json>", "unset <file> <key>", "add <file> <key> <json>", "remove <file> <key> <json>", "create <file>", "replace <file>", "delete <file>"} {
		cmd := &cobra.Command{Use: use, Args: cobra.ExactArgs(len(strings.Fields(use)) - 1), RunE: runConfigWrite, SilenceUsage: true}
		cmd.Flags().Bool("tracked", false, "Allow changes to a tracked file")
		cmd.Flags().Bool("dry-run", false, "Preview the change without writing")
		if cmd.Name() == "create" || cmd.Name() == "replace" {
			cmd.Flags().String("from", "", "Read content from this file")
			_ = cmd.MarkFlagRequired("from")
		}
		commands = append(commands, cmd)
	}
	return commands
}

func runConfigWrite(cmd *cobra.Command, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	project, err := configProjectDir()
	if err != nil {
		return err
	}
	w := config.Writer{Versions: config.Versions{Home: home, Project: project}}
	w.DryRun, _ = cmd.Flags().GetBool("dry-run")
	w.Tracked, _ = cmd.Flags().GetBool("tracked")
	r, err := dispatchWrite(w, cmd, args)
	if err != nil {
		if r.Backup != "" {
			return fmt.Errorf("backup at %s: %w", r.Backup, err)
		}
		return err
	}
	out := cmd.OutOrStdout()
	fmt.Fprint(out, r.Diff)
	if r.Backup != "" {
		fmt.Fprintf(out, "Backup: %s\n", r.Backup)
	} else if !w.DryRun && cmd.Name() == "create" {
		fmt.Fprintln(out, "Backup: none (new file)")
	}
	return nil
}

func dispatchWrite(w config.Writer, cmd *cobra.Command, args []string) (config.Change, error) {
	switch cmd.Name() {
	case "set":
		return w.Set(args[0], args[1], args[2])
	case "unset":
		return w.Unset(args[0], args[1])
	case "add":
		return w.Add(args[0], args[1], args[2])
	case "remove":
		return w.Remove(args[0], args[1], args[2])
	case "delete":
		return w.Delete(args[0])
	default:
		from, _ := cmd.Flags().GetString("from")
		if !filepath.IsAbs(from) {
			from = filepath.Join(w.Project, from)
		}
		b, err := os.ReadFile(from)
		if err != nil {
			return config.Change{}, err
		}
		if cmd.Name() == "create" {
			return w.Create(args[0], string(b))
		}
		return w.Replace(args[0], string(b))
	}
}
