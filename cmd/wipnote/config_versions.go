package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/config"
	"github.com/spf13/cobra"
)

func runVersion(cmd *cobra.Command, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	project, err := configProjectDir()
	if err != nil {
		return err
	}
	root := filepath.Join(home, ".wipnote", "config")
	if dry, _ := cmd.Flags().GetBool("dry-run"); dry {
		diff, err := (config.Versions{Home: home, Project: project}).PreviewRollback(args[0], args[1])
		fmt.Fprint(cmd.OutOrStdout(), diff)
		return err
	}
	store, err := config.Open(root)
	if err != nil {
		return err
	}
	v := config.Versions{Store: store, Home: home, Project: project}
	return dispatchVersion(cmd, args, v)
}

func dispatchVersion(cmd *cobra.Command, args []string, v config.Versions) error {
	switch cmd.Name() {
	case "save":
		message, _ := cmd.Flags().GetString("message")
		changed, err := v.Snapshot(message)
		if err == nil {
			if changed {
				fmt.Fprintln(cmd.OutOrStdout(), "Saved configuration")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "No configuration changes")
			}
		}
		return err
	case "rollback":
		backup, err := v.Rollback(args[0], args[1])
		if backup != "" {
			fmt.Fprintln(cmd.OutOrStdout(), "Backup:", backup)
			if err == nil && strings.HasSuffix(args[1], ".json") {
				fmt.Fprintln(cmd.ErrOrStderr(), "JSON key order and spacing may change.")
			}
		}
		return err
	case "log":
		path := ""
		if len(args) > 0 {
			path = v.Path(args[0])
		}
		log, err := v.Log(path, 0)
		for _, entry := range log {
			fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\n", entry.ID, entry.Time.Format("2006-01-02 15:04:05"), entry.Source, entry.Message)
		}
		return err
	default:
		return configDiff(cmd, v, args)
	}
}
func configVersions() []*cobra.Command {
	run := runVersion
	save := &cobra.Command{Use: "save", Short: "Save filtered configuration", Args: cobra.NoArgs, RunE: run}
	save.Flags().StringP("message", "m", "Save configuration", "Version message")
	rollback := &cobra.Command{Use: "rollback <version> <path>", Short: "Restore a configuration file", Args: cobra.ExactArgs(2), RunE: run}
	rollback.Flags().Bool("dry-run", false, "Preview filtered changes without writing")
	return []*cobra.Command{save,
		{Use: "log [path]", Short: "List configuration versions", Args: cobra.MaximumNArgs(1), RunE: run},
		{Use: "diff <version> [version] [path]", Short: "Compare configuration versions", Args: cobra.RangeArgs(1, 3), RunE: run},
		rollback}
}

func configDiff(cmd *cobra.Command, v config.Versions, args []string) error {
	b, path := "", ""
	if len(args) == 3 {
		b, path = args[1], args[2]
	} else if len(args) == 2 {
		// Let the store try the revision first, including tags that look like paths.
		diff, err := v.Diff(args[0], args[1], "")
		if err == nil {
			fmt.Fprint(cmd.OutOrStdout(), diff)
			return nil
		}
		path = args[1]
		history, logErr := v.Log(v.Path(path), 1)
		if logErr != nil {
			return logErr
		}
		if path == "" || len(history) == 0 {
			return fmt.Errorf("unknown revision or path %q: %w", path, err)
		}
	}
	diff, err := v.Diff(args[0], b, v.Path(path))
	if err == nil {
		fmt.Fprint(cmd.OutOrStdout(), diff)
	}
	return err
}
