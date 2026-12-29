package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/config"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/spf13/cobra"
)

func configCmd() *cobra.Command {
	root := &cobra.Command{Use: "config", Hidden: true, Short: "Inspect harness configuration"}
	var asJSON bool
	root.PersistentFlags().BoolVar(&asJSON, "json", false, "Print JSON")
	run := func(cmd *cobra.Command, args []string) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		project, err := configProjectDir()
		if err != nil {
			return err
		}
		if len(args) == 0 {
			return listConfig(cmd, home, project, asJSON)
		}
		data, err := config.Show(home, project, args[0])
		if err != nil {
			return err
		}
		if asJSON && !json.Valid(data) {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(string(data))
		}
		_, err = cmd.OutOrStdout().Write(data)
		return err
	}
	root.AddCommand(configWhyCmd(&asJSON))
	root.AddCommand(&cobra.Command{Use: "list", Short: "List configuration files", Args: cobra.NoArgs, RunE: run},
		&cobra.Command{Use: "show <path>", Short: "Show filtered configuration", Args: cobra.ExactArgs(1), RunE: run})
	root.AddCommand(configVersions()...)
	root.AddCommand(configWrites()...)
	return root
}

func listConfig(cmd *cobra.Command, home, project string, asJSON bool) error {
	entries, err := config.List(home, project)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if asJSON {
		return json.NewEncoder(out).Encode(entries)
	}
	for _, e := range entries {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\ttracked=%t\t%s\t%s\n", e.Path, e.Scope, e.Kind, e.Format, e.Tracked, e.Writer, e.Error); err != nil {
			return err
		}
	}
	return nil
}

func configProjectDir() (string, error) {
	dir := projectDirFlag
	if dir == "" && os.Getenv("WIPNOTE_PROJECT_DIR") == "" {
		dir = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	owner, err := paths.ResolveProjectDir(paths.ProjectDirOptions{ExplicitDir: dir})
	if err != nil {
		// Config also works in ordinary directories without a wipnote store.
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() || paths.IsExternalStore(dir) {
			return "", err
		}
		owner = dir
	}
	return filepath.Abs(paths.CodeRoot(owner))
}
