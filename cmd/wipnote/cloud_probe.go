package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/spf13/cobra"
)

func cloudProbeCmd() *cobra.Command {
	var harness, base string
	cmd := &cobra.Command{Use: "probe", Short: "Run setup checks in a vendor cloud session and record proof for this definition", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, _, err := openCloudService()
			if err != nil {
				return err
			}
			selected, err := svc.Choose(harness)
			if err != nil {
				return err
			}
			project, err := os.Getwd()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			hash, left, err := svc.Probe(ctx, selected, project, base)
			printLeftovers(cmd, "probe", left)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Cloud checks passed for", selected, hash)
			return nil
		}}
	cmd.Flags().StringVar(&harness, "harness", "", "codex or claude")
	cmd.Flags().StringVar(&base, "base", "", "pushed base branch")
	return cmd
}

// printLeftovers names the commits of a run that should have made none.
func printLeftovers(cmd *cobra.Command, what string, c cloud.Collection) {
	for _, sha := range c.Commits {
		fmt.Fprintf(cmd.ErrOrStderr(), "wipnote: the %s left a commit: %s %s\n", what, c.Branch, sha)
	}
	for _, stray := range c.Strays {
		fmt.Fprintf(cmd.ErrOrStderr(), "wipnote: a change outside its branch during the %s: %s\n", what, stray)
	}
}
