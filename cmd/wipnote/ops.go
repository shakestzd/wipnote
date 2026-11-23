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
	cmd.AddCommand(opsVerifyCmd(), opsSyncCmd())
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

This command replays every feature, bug and spike and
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

func opsSyncCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sync <folder>",
		Short: "Merge this store's work items with other copies through a shared folder",
		Long: `Two copies of a store, on two machines or for two people, merge through a
plain folder that both can reach: a synced folder, a network share, or a
checkout of any repository. Each copy runs this command with that folder.

For every feature, bug and spike it takes in the change files the store lacks,
writes the item's HTML from the merged log, and copies out the change files
the folder lacks. Plan and track files merge whole: the later write wins. The
session, gate, delegation, claim and run ledgers merge row by row, so every
copy keeps every row. Change files are immutable, so the order in which copies
sync does not matter. When two copies changed the same field, the later change
wins. Changes to different fields, properties or edges are all kept. A delete
wins over any edit.

It refuses a folder inside a wipnote store. It rejects an incoming file whose
content does not match its name or whose clock is more than a day ahead.
Raw session transcripts and event files stay on the machine that made them.
A deleted plan or track file comes back from another copy.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runOpsSync(cmd.OutOrStdout(), args[0])
		},
	}
	return cmd
}

func runOpsSync(w io.Writer, folder string) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	r, err := workitem.SyncOpLog(wipnoteDir, folder)
	for _, rej := range r.Rejected {
		fmt.Fprintf(w, "rejected  %s\n", rej)
	}
	for _, id := range r.Updated {
		fmt.Fprintf(w, "updated   %s\n", id)
	}
	for _, id := range r.Removed {
		fmt.Fprintf(w, "removed   %s\n", id)
	}
	fmt.Fprintf(w, "Received %d change(s) and sent %d. Updated %d item(s), removed %d, rejected %d file(s).\n",
		r.Received, r.Sent, len(r.Updated), len(r.Removed), len(r.Rejected))
	if r.Skipped > 0 {
		fmt.Fprintf(w, "%d item(s) in the folder are of a type that does not sync.\n", r.Skipped)
	}
	if err != nil {
		return fmt.Errorf("ops sync: %w", err)
	}
	return nil
}
