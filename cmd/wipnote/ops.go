package main

import (
	"fmt"
	"io"

	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/spf13/cobra"
)

func opsCmd() *cobra.Command {
	// Hidden: a maintenance check, kept out of the compact help agents read.
	cmd := &cobra.Command{Use: "ops", Short: "Inspect the store's operation log", Hidden: true}
	cmd.AddCommand(opsVerifyCmd())
	return cmd
}

func opsVerifyCmd() *cobra.Command {
	var repair bool
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Check that each work item's operation log replays to its HTML",
		Long: `Each write of a work item appends one immutable change file under
.wipnote/ops/<id>/. Replaying an item's changes in file-name order gives the
item's state.

This command replays every feature, bug, spike, track, plan and spec and
compares the result with the item's HTML, which stays the source of truth. A
log is behind when the item was written before the log existed, or by a writer
that skips it.

With --repair it appends the change that catches each such log up. It never
changes an HTML file or an existing change file. It exits with an error when a
log is still behind.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runOpsVerify(cmd.OutOrStdout(), repair)
		},
	}
	cmd.Flags().BoolVar(&repair, "repair", false, "append the change that catches each behind log up")
	return cmd
}

func runOpsVerify(w io.Writer, repair bool) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	r, err := workitem.VerifyOpLog(wipnoteDir, repair)
	if err != nil {
		return fmt.Errorf("ops verify: %w", err)
	}
	for _, u := range r.Unread {
		fmt.Fprintf(w, "unreadable  %s\n", u)
	}
	const maxListed = 20
	label := "behind     "
	if repair {
		label = "caught up  "
	}
	for i, id := range r.Behind {
		if i == maxListed {
			fmt.Fprintf(w, "... and %d more\n", len(r.Behind)-maxListed)
			break
		}
		fmt.Fprintf(w, "%s %s\n", label, id)
	}
	fmt.Fprintf(w, "Checked %d item(s): %d log(s) match the HTML, %d behind, %d unreadable.\n", r.Checked, r.Matching, len(r.Behind), len(r.Unread))
	left := len(r.Behind) - r.Repaired
	if repair && r.Repaired > 0 {
		fmt.Fprintf(w, "Caught up %d log(s).\n", r.Repaired)
	}
	if left > 0 {
		return fmt.Errorf("ops verify: %d log(s) are behind their HTML; run `wipnote ops verify --repair`", left)
	}
	return nil
}
