package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/scratch"
)

func scratchKeepCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "keep <absolute file>",
		Short: "Save one scratch file that was skipped, and pin it",
		Long: `Saves one file from a session's scratchpad that the automatic pass skipped,
and pins it, so 'wipnote scratch prune' never removes it.

The file must be inside a scratchpad that this project has recorded, which
happens when a session's first turn ends. A file that matches a secret
pattern, a binary file and a file over the size limits are refused.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			d, err := scratch.Keep(store, args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Saved and pinned %s (session %s)\n%s\n", draftName(d.Path), d.SessionID, d.StorePath)
			return err
		},
	}
}
