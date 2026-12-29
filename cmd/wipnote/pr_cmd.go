package main

import "github.com/spf13/cobra"

func prCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "pr", Short: "Open a pull request and follow it until it is ready"}
	cmd.AddCommand(
		// one subcommand per line, in the order needs, open, follow
		prNeedsCmd(),
	)
	return cmd
}
