package main

import (
	"fmt"
	"io"

	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/spf13/cobra"
)

func worktreeSweepCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "sweep",
		Short: "Delete merged local branches (dry run unless --yes)",
		Long: `Delete local branches that are merged into the default branch: by
ancestry, by squash, by patch match or through a GitHub PR with the same head that
was merged into it. Every tip is first saved under
refs/wipnote-archive/<branch>/<commit>. "git branch <name> <ref>" restores it.
A patch match compares whitespace too and needs git 2.39 or later. A branch that
holds a merge commit matches only as one squashed patch. A branch whose patch the
default branch reverted does not match.
The default branch, branches with an open pull request and unmerged branches are
kept. So are branches that a worktree has checked out, is rebasing or is
bisecting. A branch of an unfinished work item is kept when its name or the store
links it to the item. Items and pull requests are read again before each delete.
Remote branches are never deleted.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			root, _, load, err := worktreeContext()
			if err != nil {
				return err
			}
			swept, err := worktree.SweepBranches(root, yes, load)
			if err != nil {
				return err
			}
			printSweepReport(c.OutOrStdout(), swept, yes)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete branches (default is a dry run)")
	return cmd
}

func printSweepReport(w io.Writer, swept []worktree.SweptBranch, applied bool) {
	verb, saved := "Would delete", "Tip would be saved at"
	if applied {
		verb, saved = "Deleted", "Tip saved at"
	}
	deletable := 0
	for _, b := range swept {
		if !b.Delete {
			continue
		}
		deletable++
		fmt.Fprintf(w, "%s: %s - %s\n", verb, b.Name, b.Merged)
		if b.Archive != "" {
			fmt.Fprintf(w, "  %s %s\n", saved, b.Archive)
		}
	}
	for _, b := range swept {
		if !b.Delete {
			fmt.Fprintf(w, "Kept: %s - %s\n", b.Name, b.Reason)
		}
	}
	if !applied && deletable > 0 {
		fmt.Fprintln(w, "\nDry run. Re-run with --yes to delete.")
	}
}
