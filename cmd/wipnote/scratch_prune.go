package main

import (
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/spf13/cobra"
)

func scratchPruneCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove saved drafts that are past retention",
		Long: fmt.Sprintf(`Remove saved drafts whose work items are all done or archived for more than
%d days, and drafts with no work item that last changed more than %[1]d days ago.

A pinned draft stays. So does a draft with an open, reopened or unknown item, or
an item with no completion date. The session's manifest keeps a row for each
removed draft, and the scratchpad is never touched.

An item file has no completion field. The date comes from its data-updated
field, which completing the item sets. A later edit to a done item moves that
date, so a draft can stay longer than the period and never shorter.`, retentionDays()),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runScratchPrune(cmd, dryRun) },
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what would go and change no file")
	return cmd
}

func retentionDays() int { return int(scratch.Retention / (24 * time.Hour)) }

func runScratchPrune(cmd *cobra.Command, dryRun bool) error {
	storeDir, err := findExistingWipnoteDir()
	if err != nil {
		return err
	}
	removed, err := scratch.Prune(scratch.PruneRequest{
		StoreDir: storeDir, Now: time.Now(), Retention: scratch.Retention,
		DoneAt: itemDoneAt(storeDir), DryRun: dryRun,
	})
	out := cmd.OutOrStdout()
	for _, d := range removed {
		fmt.Fprintln(out, printableName(d.CopyPath))
	}
	switch {
	case len(removed) == 0:
		fmt.Fprintln(out, "No saved drafts to remove.")
	case dryRun:
		fmt.Fprintf(out, "Would remove %d saved draft(s).\n", len(removed))
	default:
		fmt.Fprintf(out, "Removed %d saved draft(s).\n", len(removed))
	}
	return err
}

// itemDoneAt looks up when a work item was completed, live or archived, and
// reads each item once.
func itemDoneAt(storeDir string) func(string) (time.Time, bool) {
	type answer struct {
		at   time.Time
		done bool
	}
	seen := map[string]answer{}
	return func(id string) (time.Time, bool) {
		a, ok := seen[id]
		if !ok {
			// The exact id only: a prefix match would be another item.
			if node, err := resolveNodeByUnionID(storeDir, id); err == nil && node.ID == id && node.Status == models.StatusDone {
				a = answer{completedAt(node), true}
			}
			seen[id] = a
		}
		return a.at, a.done
	}
}

// completedAt is the completion date of a done item. The model has no such
// field and the file records no status change, so this reads data-updated,
// which Complete sets. It is never earlier than the completion.
func completedAt(node *models.Node) time.Time { return node.UpdatedAt }
