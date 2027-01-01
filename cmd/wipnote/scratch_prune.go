package main

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/shakestzd/wipnote/core/workitem"
)

func scratchPruneCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove saved drafts whose work is long done",
		Long: fmt.Sprintf(`Removes the saved copy of a draft %[1]d days after every work item it belongs
to was done, or when the draft is %[1]d days old and has no item. A pinned draft
stays, and so does one with an open item, or an item with no readable
completion date. The manifest keeps a row for each removed draft. The
scratchpad itself is never touched.`, int(scratch.Retention.Hours()/24)),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runScratchPrune(cmd.OutOrStdout(), dryRun)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what would go and change no file")
	return cmd
}

func runScratchPrune(out io.Writer, dryRun bool) error {
	store, err := findExistingWipnoteDir()
	if err != nil {
		return err
	}
	gone, err := scratch.Prune(scratch.PruneRequest{
		StoreDir: store, Now: time.Now(), DryRun: dryRun, Completed: completionDates(store),
	})
	verb := "Removed"
	if dryRun {
		verb = "Would remove"
	}
	if len(gone) == 0 {
		fmt.Fprintln(out, "No saved drafts to remove.")
	} else {
		fmt.Fprintf(out, "%s %d saved draft(s):\n", verb, len(gone))
	}
	for _, d := range gone {
		fmt.Fprintf(out, "  %s\n", draftName(d.StorePath))
	}
	return err
}

// completionDates returns a lookup of when an item was completed, which reads
// each item once.
func completionDates(store string) func(string) (time.Time, bool) {
	type answer struct {
		at   time.Time
		done bool
	}
	seen := map[string]answer{}
	return func(id string) (time.Time, bool) {
		a, ok := seen[id]
		if !ok {
			a.at, a.done = completedAt(readItem(store, id))
			seen[id] = a
		}
		return a.at, a.done
	}
}

// completedAt is the completion date of a done item. The model has no field of
// its own for it, so this reads UpdatedAt (data-updated), which Complete sets
// together with the done status. A later edit of a done item moves it forward,
// so a draft can stay longer than the rule says, and never shorter.
func completedAt(node *models.Node) (time.Time, bool) {
	if node == nil || node.Status != models.StatusDone || node.UpdatedAt.IsZero() {
		return time.Time{}, false
	}
	return node.UpdatedAt, true
}

// readItem loads an item from its file, or from the archive when it has none.
// It returns nil for an item that cannot be read.
func readItem(store, id string) *models.Node {
	if path := workitem.NodePath(store, id); path != "" {
		node, err := htmlparse.ParseFile(path)
		if err != nil {
			return nil
		}
		return node
	}
	node, err := resolveArchivedNode(store, id)
	if err != nil {
		return nil
	}
	return node
}
