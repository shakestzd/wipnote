package main

import (
	"fmt"
	"io"
	"os"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/spf13/cobra"
)

func storeAdoptCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "adopt [store-id | old-project-path | store-path]",
		Short: "Give this project the store of a folder that moved or was cloned again",
		Long: `Every store has an id, shown by wipnote status. A git repo keeps the id of its
store in its local git config, so wipnote finds the store again on its own
after the repo's folder moves.

Run this command where that cannot work: in a folder outside git that moved,
or in a fresh clone, whose git config is new. Name the store by its id, by the
path the project used to have, or by the store's own path. With no argument
the command uses the id in the repo's git config, or lists the stores whose
project folder is gone.

The project must have no store of its own, and the named store's old project
folder must be gone: a store serves one project.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref := ""
			if len(args) == 1 {
				ref = args[0]
			}
			return runStoreAdopt(cmd.OutOrStdout(), ref)
		},
	}
}

func runStoreAdopt(w io.Writer, ref string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("store adopt: %w", err)
	}
	if ref == "" {
		if ref = paths.RepoStoreID(cwd); ref == "" {
			return listOrphanedStores(w)
		}
	}
	s, ok := paths.FindStore(ref)
	if !ok {
		return fmt.Errorf("store adopt: no store matches %q; run `wipnote store adopt` with no argument to list candidates", ref)
	}
	root, err := paths.AdoptStore(s.Root, cwd)
	if err != nil {
		return fmt.Errorf("store adopt: %w", err)
	}
	if root == s.Root {
		fmt.Fprintf(w, "This project already uses the store at %s.\n", root)
		return nil
	}
	fmt.Fprintf(w, "This project now uses store %s at %s.\nIt served %s before.\n", paths.StoreID(root), root, s.CodeRoot)
	return nil
}

// listOrphanedStores prints the stores whose project folder is gone, which are
// the ones a moved or re-cloned project can adopt.
func listOrphanedStores(w io.Writer) error {
	n := 0
	for _, s := range paths.ListStores() {
		if !s.Orphaned {
			continue
		}
		if n == 0 {
			fmt.Fprintln(w, "Stores whose project folder is gone:")
		}
		n++
		id := s.ID
		if id == "" {
			id = s.Root // made before stores had ids; its path names it
		}
		fmt.Fprintf(w, "  %s  served %s\n", id, s.CodeRoot)
	}
	if n == 0 {
		fmt.Fprintln(w, "No store is waiting for a project: every store's project folder still exists.")
		return nil
	}
	fmt.Fprintln(w, "Run `wipnote store adopt <id or path>` in the project that should use one.")
	return nil
}

// adoptMovedStore re-keys the store of a repo whose folder moved, before any
// command looks for a store there (feat-0c25536f). The repo's git config still
// names the store, and the store's recorded project folder is gone. A problem
// is a notice on w and never stops the command.
func adoptMovedStore(w io.Writer) {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	s, ok := paths.MovedProjectStore(cwd)
	if !ok {
		return
	}
	root, err := paths.AdoptStore(s.Root, cwd)
	if err != nil {
		fmt.Fprintf(w, "wipnote: this project's store %s still points at %s: %v\n", s.ID, s.CodeRoot, err)
		return
	}
	fmt.Fprintf(w, "wipnote: this project moved from %s. Its store %s followed it to %s.\n", s.CodeRoot, s.ID, root)
}

// recordStoreID gives the working folder's store an id when it has none, and
// writes the id to the repo's local git config. Stores made before ids existed
// get one the first time a command runs in their project.
func recordStoreID(w io.Writer) {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	owner := paths.StoreOwnerFor(cwd)
	if !paths.IsExternalStore(owner) {
		return
	}
	if _, err := paths.EnsureStoreID(owner); err != nil {
		fmt.Fprintf(w, "wipnote: could not give the store at %s an id: %v\n", owner, err)
	}
}
