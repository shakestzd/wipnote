package main

import (
	"errors"
	"fmt"

	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/spf13/cobra"
)

func scratchKeepCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "keep <absolute-file>",
		Short: "Save and pin one scratch file that was not saved",
		Long: `Save one scratch file that wipnote skipped, such as a script or a draft
inside a clone, and pin it so that it never expires.

The file must be inside a scratchpad that a saved manifest of this project
records. A session gets its manifest when its first turn ends. A file that
matches a secret pattern, or is over the size limits, is refused.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			storeDir, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			d, err := scratch.Keep(storeDir, args[0])
			if errors.Is(err, scratch.ErrOutsideScratchpad) {
				return fmt.Errorf("keep %s: %w. If its session has not finished a turn yet, retry after the turn ends", printableName(args[0]), err)
			}
			if err != nil {
				return fmt.Errorf("keep %s: %w", printableName(args[0]), err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Kept %s from session %s.\n  %s\n", printableName(d.Path), d.SessionID, printableName(d.CopyPath))
			return nil
		},
	}
}
