package main

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/spf13/cobra"
)

func scratchListCmd() *cobra.Command {
	var workItem, session string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List saved drafts, newest first",
		Long: `List saved scratch drafts, newest first. Times are UTC and say when the
draft last changed.

With no flag, list the project's drafts and count the unsaved files of each
session. --session also lists that session's unsaved files and why each was not
saved.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			storeDir, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			return runScratchList(cmd, storeDir, scratch.Filter{SessionID: session, WorkItem: workItem})
		},
	}
	cmd.Flags().StringVar(&workItem, "work-item", "", "only drafts saved while this work item was active")
	cmd.Flags().StringVar(&session, "session", "", "only this session, with its unsaved files")
	return cmd
}

func runScratchList(cmd *cobra.Command, storeDir string, f scratch.Filter) error {
	var itemErr error
	if f.WorkItem != "" {
		// A draft can outlive its item's file, so an unknown id still gets a
		// lookup as typed.
		if node, err := resolveNodeByUnionID(storeDir, f.WorkItem); err == nil {
			f.WorkItem = node.ID
		} else {
			itemErr = err
		}
	}
	drafts, err := scratch.Drafts(storeDir, f)
	if len(drafts) == 0 && f.SessionID != "" && f.WorkItem == "" {
		if err != nil {
			return err
		}
		return fmt.Errorf("session %s has no saved drafts and no unsaved files recorded", f.SessionID)
	}
	warnScratch(cmd, err)
	out := cmd.OutOrStdout()
	saved, unsaved := splitSaved(drafts)
	if len(saved) == 0 {
		fmt.Fprintln(out, "No saved drafts.")
		if itemErr != nil {
			fmt.Fprintf(out, "%v\n", itemErr)
		}
	} else {
		printSavedDrafts(out, saved)
	}
	switch {
	case f.WorkItem != "" || len(unsaved) == 0:
	case f.SessionID != "":
		printUnsavedRows(out, unsaved)
	default:
		printUnsavedCounts(out, unsaved)
	}
	return nil
}

func printSavedDrafts(out io.Writer, drafts []scratch.Draft) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CHANGED (UTC)\tSESSION\tSIZE\tDRAFT\tSTORE PATH")
	for _, d := range drafts {
		name := printableName(d.Path)
		if d.Pinned {
			name += " [pinned]"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", draftTime(d), d.SessionID, humanBytes(d.Size), name, printableName(d.CopyPath))
	}
	w.Flush()
}

func printUnsavedRows(out io.Writer, drafts []scratch.Draft) {
	fmt.Fprintln(out, "\nUnsaved files:")
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CHANGED (UTC)\tSIZE\tREASON\tFILE")
	for _, d := range drafts {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", draftTime(d), humanBytes(d.Size), d.UnsavedReason(), printableName(d.Path))
	}
	w.Flush()
}

// printUnsavedCounts prints one count per session, the session with the
// newest unsaved file first.
func printUnsavedCounts(out io.Writer, drafts []scratch.Draft) {
	counts := map[string]int{}
	var order []string
	for _, d := range drafts {
		if counts[d.SessionID] == 0 {
			order = append(order, d.SessionID)
		}
		counts[d.SessionID]++
	}
	fmt.Fprintln(out, "\nUnsaved files by session (list them with --session <id>):")
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, id := range order {
		fmt.Fprintf(w, "%s\t%d\n", id, counts[id])
	}
	w.Flush()
}

func draftTime(d scratch.Draft) string {
	return d.Modified().UTC().Format("2006-01-02 15:04")
}
