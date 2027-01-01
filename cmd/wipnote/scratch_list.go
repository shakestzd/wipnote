package main

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/shakestzd/wipnote/core/workitem"
)

// scratchFilter narrows a list. Empty fields match everything.
type scratchFilter struct{ workItem, session string }

func scratchListCmd() *cobra.Command {
	var f scratchFilter
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List saved drafts, newest first",
		Long: `Lists the saved drafts of the project, newest first, with session, date (UTC),
size and store path, then how many files each session did not save.

--work-item lists only the drafts of one item. --session lists one session's
drafts and every file it did not save, with the reason.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			return runScratchList(cmd.OutOrStdout(), cmd.ErrOrStderr(), store, f)
		},
	}
	cmd.Flags().StringVar(&f.workItem, "work-item", "", "list only drafts saved while this item was active")
	cmd.Flags().StringVar(&f.session, "session", "", "list one session, with the files it did not save")
	return cmd
}

func runScratchList(out, warn io.Writer, store string, f scratchFilter) error {
	all, err := scratch.LoadAll(store)
	if err != nil {
		fmt.Fprintf(warn, "warning: %v\n", err)
	}
	if f.session != "" {
		if all = onlySession(all, f.session); len(all) == 0 {
			return fmt.Errorf("no readable scratch manifest for session %q", f.session)
		}
	}
	drafts := selectDrafts(all, store, func(scratch.Draft) bool { return true })
	if f.workItem != "" {
		if drafts, err = itemDrafts(all, store, f.workItem); err != nil {
			return err
		}
	}
	if err := printDrafts(out, drafts); err != nil {
		return err
	}
	switch {
	case f.workItem != "":
		return nil
	case f.session != "":
		return printUnsaved(out, all[0].Unsaved())
	}
	printUnsavedCounts(out, all)
	return nil
}

func onlySession(all []scratch.Manifest, session string) []scratch.Manifest {
	for _, m := range all {
		if m.SessionID == session {
			return []scratch.Manifest{m}
		}
	}
	return nil
}

// itemDrafts are the drafts of the item that id names. The id as given is
// tried first, because an archived item has no file to resolve it against.
func itemDrafts(all []scratch.Manifest, store, id string) ([]scratch.Draft, error) {
	if drafts := draftsForItem(all, store, id); len(drafts) > 0 {
		return drafts, nil
	}
	full, err := workitem.ResolvePartialID(store, id)
	if err != nil {
		return nil, err
	}
	return draftsForItem(all, store, full), nil
}

func printDrafts(out io.Writer, drafts []scratch.Draft) error {
	if len(drafts) == 0 {
		_, err := fmt.Fprintln(out, "No saved drafts.")
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SESSION\tDATE\tSIZE\tPINNED\tPATH\tSTORE PATH")
	for _, d := range drafts {
		pinned := "-"
		if d.Pinned {
			pinned = "yes"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", d.SessionID, d.ModTime().UTC().Format("2006-01-02 15:04"),
			humanBytes(d.Size), pinned, draftName(d.Path), draftName(d.StorePath))
	}
	return w.Flush()
}

func printUnsaved(out io.Writer, rows []scratch.Row) error {
	if len(rows) == 0 {
		return nil
	}
	fmt.Fprintln(out, "\nNot saved:")
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PATH\tKIND\tSIZE\tREASON")
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", draftName(r.Path), r.Kind, humanBytes(r.Size), unsavedReason(r))
	}
	return w.Flush()
}

func printUnsavedCounts(out io.Writer, all []scratch.Manifest) {
	header := "\nNot saved, by session ('wipnote scratch list --session <id>' names the files):\n"
	for _, m := range all {
		if n := len(m.Unsaved()); n > 0 {
			fmt.Fprintf(out, "%s  %s: %d\n", header, m.SessionID, n)
			header = ""
		}
	}
}
