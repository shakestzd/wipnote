package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/spf13/cobra"
)

// Register in root_commands.go: worktreeCmd()
func worktreeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "worktree",
		Short: "List and clean up the repo's git worktrees",
	}
	cmd.AddCommand(worktreeListCmd(), worktreeCleanCmd(), worktreeSweepCmd())
	return cmd
}

func worktreeRoots() (root, cwd string, err error) {
	if cwd, err = os.Getwd(); err != nil {
		return "", "", err
	}
	if root = paths.MainRepoRoot(cwd); root == "" {
		return "", "", fmt.Errorf("not inside a git repository")
	}
	return root, cwd, nil
}

// worktreeContext is the repo and caller folder a worktree command acts on,
// with the loader of the lookups that keep live work.
func worktreeContext() (root, cwd string, load func() (worktree.Guards, error), err error) {
	if root, cwd, err = worktreeRoots(); err != nil {
		return "", "", nil, err
	}
	return root, cwd, func() (worktree.Guards, error) {
		wipnoteDir, err := cleanupStore(root)
		if err != nil || wipnoteDir == "" {
			return worktree.Guards{}, err
		}
		return worktreeGuards(wipnoteDir)
	}, nil
}

// cleanupStore is the store that knows the live work of the repo at root: the
// one that serves its main checkout. It is "" when the repo has none. A store
// that cannot be read is an error, never none. A flag or an inherited
// WIPNOTE_PROJECT_DIR can name another store, and that is an error too. It may
// be another project's, or a linked worktree's older copy.
func cleanupStore(root string) (string, error) {
	owner, err := paths.StoreOwnerStrict(root)
	if err != nil {
		return "", fmt.Errorf("cannot tell which work is live: %w", err)
	}
	named, err := findExistingWipnoteDir()
	switch {
	case errors.Is(err, paths.ErrNoStore) && owner == "":
		return "", nil // no store, so no items or workers
	case err != nil && !errors.Is(err, paths.ErrNoStore):
		return "", err
	case owner == "":
		return "", fmt.Errorf("the store %s does not serve the main checkout %s", named, root)
	}
	wipnoteDir := filepath.Join(owner, ".wipnote")
	if err == nil && !sameDir(named, wipnoteDir) {
		return "", fmt.Errorf("the store %s is not %s, which serves the main checkout %s", named, wipnoteDir, root)
	}
	return wipnoteDir, nil
}

// listWorktrees lists every worktree even when the guards cannot be read; it
// then warns and marks removability unknown. Only clean refuses.
func listWorktrees(warn io.Writer) ([]worktree.Entry, error) {
	root, cwd, load, err := worktreeContext()
	if err != nil {
		return nil, err
	}
	guards, guardErr := load()
	entries, err := worktree.ListWorktrees(root, cwd, guards)
	if err != nil || guardErr == nil {
		return entries, err
	}
	fmt.Fprintf(warn, "Warning: cannot tell what is removable: %v\n", guardErr)
	for i := range entries {
		entries[i].Removable, entries[i].RemovableUnknown, entries[i].Reason = false, true, "unknown"
	}
	return entries, nil
}

func worktreeListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Show every worktree with its branch, dirty state and merged state",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			entries, err := listWorktrees(c.ErrOrStderr())
			if err != nil {
				return err
			}
			if asJSON {
				return writeWorktreeJSON(c.OutOrStdout(), entries)
			}
			printWorktreeTable(c.OutOrStdout(), entries)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return cmd
}

func worktreeCleanCmd() *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "clean",
		Short: "Remove clean, merged worktrees and their local branches (dry run unless --yes)",
		Long: `Remove worktrees whose branch is merged upstream (ancestor of the default
branch, squash-merged, or a GitHub PR with the same head that was merged into the
default branch) and that have no tracked changes or untracked files. Edits hidden
by git's assume-unchanged or skip-worktree flags count as tracked changes. The
main checkout, the current worktree, locked worktrees and the worktrees of
unfinished work items and open delegate runs are kept. A store, item, branch record, run or ledger that cannot
be read stops the command before it removes anything. Each is read again before
every removal, and a worktree it can no longer check is kept.

Gitignored files and folders are first archived to archive/worktrees in the
store. More than 200 MB of them keeps the worktree, and so does a store that
cannot take the archive. The archive holds content, modes and links. It does not
hold extended attributes or macOS resource forks. Clean moves the worktree aside
and compares its files with the archive just before it removes it. A program
with its working directory or an open file there keeps the worktree, unless it
belongs to another user and the system hides it. An archive that something
deletes during the removal is written again.

A branch is deleted only when its commits are pushed, in the default branch or
the head of such a PR, and it gained none meanwhile. Remote branches are never
deleted.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			root, cwd, load, err := worktreeContext()
			if err != nil {
				return err
			}
			entries, err := worktree.CleanWorktrees(root, cwd, yes, load)
			if err != nil {
				return err
			}
			if asJSON {
				return writeWorktreeJSON(c.OutOrStdout(), entries)
			}
			printCleanReport(c.OutOrStdout(), entries, yes)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove worktrees (default is a dry run)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return cmd
}

func writeWorktreeJSON(w io.Writer, entries []worktree.Entry) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(entries)
}

func printWorktreeTable(w io.Writer, entries []worktree.Entry) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PATH\tBRANCH\tDIRTY\tLOCKED\tMERGED\tWORK ITEM\tREMOVABLE\tMARK")
	for _, e := range entries {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", e.RelPath, orDash(e.Branch),
			dirtyLabel(e), yesNo(e.Locked), e.Merged, orDash(e.WorkItem), removableLabel(e), markLabel(e))
	}
	tw.Flush()
}

func printCleanReport(w io.Writer, entries []worktree.Entry, applied bool) {
	verb := "Would remove"
	if applied {
		verb = "Removed"
	}
	removable := 0
	for _, e := range entries {
		if e.Removable || strings.HasPrefix(e.Action, "removed") {
			removable++
			note := strings.TrimPrefix(e.Action, "removed") // why the branch stayed
			fmt.Fprintf(w, "%s: %s (%s) - %s%s\n", verb, e.RelPath, orDash(e.Branch), e.Reason, note)
			if e.Archive != "" {
				fmt.Fprintf(w, "  Ignored files archived to %s\n", e.Archive)
			}
		}
	}
	for _, e := range entries {
		if !e.Removable && (e.Action == "" || e.Action == "kept") {
			fmt.Fprintf(w, "Kept: %s (%s) - %s\n", e.RelPath, orDash(e.Branch), e.Reason)
			if e.Archive != "" {
				fmt.Fprintf(w, "  Ignored files archived to %s\n", e.Archive)
			}
		}
	}
	if !applied && removable > 0 {
		fmt.Fprintln(w, "\nDry run. Re-run with --yes to remove.")
	}
}

func removableLabel(e worktree.Entry) string {
	if e.RemovableUnknown {
		return "unknown"
	}
	return yesNo(e.Removable)
}

func dirtyLabel(e worktree.Entry) string {
	switch {
	case e.Tracked && e.Untracked:
		return "tracked+untracked"
	case e.Tracked:
		return "tracked"
	case e.Untracked:
		return "untracked"
	}
	return "clean"
}

func markLabel(e worktree.Entry) string {
	switch {
	case e.Main && e.Current:
		return "main, current"
	case e.Main:
		return "main"
	case e.Current:
		return "current"
	}
	return ""
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
