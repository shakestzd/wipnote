package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/shakestzd/wipnote/core/config"
	"github.com/spf13/cobra"
)

func configWhyCmd(asJSON *bool) *cobra.Command {
	var needed, scoped bool
	cmd := &cobra.Command{
		Use:   "why <tool> | why --needed",
		Short: "Explain permission rules or find blocked plugin tools",
		Args: func(cmd *cobra.Command, args []string) error {
			if needed {
				return cobra.NoArgs(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			project, err := configProjectDir()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if needed {
				rows, err := config.NeededWithScope(home, project, scoped)
				if err != nil {
					return err
				}
				if *asJSON {
					return json.NewEncoder(out).Encode(rows)
				}
				printNeededReport(out, rows)
				return nil
			}
			row, err := config.Why(home, project, args[0])
			if err != nil {
				return err
			}
			if *asJSON {
				return json.NewEncoder(out).Encode(row)
			}
			printExplanation(out, row)
			return nil
		},
	}
	cmd.Flags().BoolVar(&needed, "needed", false, "List denied tools required by enabled plugin commands")
	cmd.Flags().BoolVar(&scoped, "scoped", false, "Include partial deny rules with --needed")

	return cmd
}

func printExplanation(out io.Writer, row config.Explanation) {
	if !row.Denied {
		fmt.Fprintf(out, "%s is not denied.\n", row.Tool)
	}
	for _, m := range row.Matches {
		fmt.Fprintf(out, "%s\tpermissions.%s\t%s\t%s\n", m.Path, m.List, m.Rule, m.Writer)
	}
	if row.Denied {
		fmt.Fprintln(out, row.Restore)
	}
}

func printNeeded(out io.Writer, row config.Explanation) {
	fmt.Fprintln(out, row.Tool)
	for _, m := range row.Matches {
		fmt.Fprintf(out, "  denied by %s in %s (%s)\n", m.Rule, m.Path, m.Writer)
	}
	for _, m := range row.LimitedBy {
		fmt.Fprintf(out, "  limited by %s in %s (%s)\n", m.Rule, m.Path, m.Writer)
	}
	fmt.Fprintf(out, "  needed by %s\n", strings.Join(row.Commands, ", "))
}

func printNeededReport(out io.Writer, rows []config.Explanation) {
	if len(rows) == 0 {
		fmt.Fprintln(out, "no blocked tool found")
		return
	}
	for _, row := range rows {
		if len(row.Commands) > 0 {
			printNeeded(out, row)
		}
	}
	heading := false
	for _, row := range rows {
		if len(row.MentionedBy) == 0 {
			continue
		}
		if !heading {
			fmt.Fprintln(out, "Mentioned tools (a guess from the command’s text)")
			heading = true
		}
		fmt.Fprintf(out, "%s mentioned by %s\n%s\n", row.Tool, strings.Join(row.MentionedBy, ", "), row.Restore)
	}
}
