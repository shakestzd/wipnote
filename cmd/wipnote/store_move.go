package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/observe/otel/collector"
	"github.com/spf13/cobra"
)

func storeMoveCmd() *cobra.Command {
	var dryRun, untrack bool
	cmd := &cobra.Command{
		Use:   "move",
		Short: "Move this project's in-repo .wipnote/ store to the app store",
		Long: `Copies the project's .wipnote/ store into the app store under
~/.wipnote/projects and makes wipnote use the copy from then on. After the move
wipnote commits work-item changes to the store's own git repository, so they no
longer land on the project's branches. Nothing else moves a store: every other
command and every launch leaves an in-repo store where it is.

Without --untrack the project keeps its folder and its git index, and the
command says so. wipnote ignores the old folder, also when an old commit puts it
back. Runtime files (locks, pids, sockets) are not copied. The move stops when
the store holds symbolic links or keeps changing during the copy.

With --untrack it also takes .wipnote/ out of the project's git index and
renames the folder to .wipnote.moved-<time>. It deletes no store record and
makes no commit: the removal is staged and you commit it. git status does not
show the renamed folder. The command names the files in it that differ from the
app store's copy and the files it did not copy. Look at them before you delete
the folder. When git refuses the removal, for example because a staged version
differs from the file, the command prints git's reason and changes nothing.
--untrack acts on the checkout you run it in. Run it again in a linked worktree or on a branch that still holds the folder.

Run the command again to take in records that a wipnote process from before the
move wrote to the old folder, or to the renamed one. It copies files that the
app store lacks, appends what a file gained and names files that differ. It
never overwrites a file in the app store.

A queued project commit is dropped only when the app store holds the same
version of its files. A checkout of another repository, such as a submodule, is
left alone.`,
		Args: cobra.NoArgs,
		// As for `store trust`: a dry run promises to change nothing, so the root's
		// pre-run must not write a session or a registry entry. The next command
		// after a real move writes both for the app store.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStoreMove(cmd.OutOrStdout(), dryRun, untrack)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the steps of the real run and change nothing")
	cmd.Flags().BoolVar(&untrack, "untrack", false, "also stage the removal of .wipnote/ from the project's git index and rename the folder")
	return cmd
}

// storeMovePlan says what a move from the current folder would do.
type storeMovePlan struct {
	cwd   string
	code  string // the project: a repo's main checkout, or the folder that holds the store
	src   string // the in-tree store folder to copy; "" once the store is moved
	rel   string // the store folder relative to a checkout's top
	owner string // the moved store's shadow root; "" before the move
	inGit bool
	note  string // something the owner should know, or ""
}

// storeDir is the project's store folder in the app store.
func (p storeMovePlan) storeDir() string {
	return filepath.Join(paths.ShadowRootFor(p.code), ".wipnote")
}

// planStoreMove finds the in-tree store that serves the working directory. An
// environment override must not send a move to another project's store, so
// only the working directory counts. ok is false when there is nothing to
// move, and why says so.
func planStoreMove() (p storeMovePlan, why string, ok bool) {
	if p, why, ok = findStoreMove(); !ok {
		return p, why, false
	}
	// project.json is a plain file. A moved_from of "../x" would send the move to
	// a folder beside the project.
	if p.owner != "" && (!filepath.IsLocal(p.rel) || filepath.Base(p.rel) != ".wipnote") {
		return p, fmt.Sprintf("%s names %q as the old store folder, which is no .wipnote folder inside the project; correct moved_from in that file", filepath.Join(p.owner, paths.ProjectFileName), filepath.ToSlash(p.rel)), false
	}
	if root := paths.ShadowRootFor(p.code); p.owner == "" && paths.IsExternalStore(root) {
		return p, fmt.Sprintf("an app store for %s already exists at %s and no move made it; remove it or merge it by hand first", p.code, root), false
	}
	return p, "", true
}

func findStoreMove() (p storeMovePlan, why string, ok bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return p, err.Error(), false
	}
	if staysInside(paths.ProjectsDir(), cwd) == nil {
		return p, cwd + " is inside wipnote's app store, which holds stores that already moved; run it in the project", false
	}
	p.cwd, p.code = cwd, paths.MainRepoRoot(cwd)
	p.inGit = p.code != ""
	owner := paths.StoreOwnerFor(cwd)
	switch {
	case paths.IsMovedStore(owner):
		p.owner, p.rel = owner, paths.MovedFrom(owner)
		if !p.inGit {
			p.code = paths.CodeRoot(owner)
		}
		return p, "", true
	case paths.IsExternalStore(owner):
		return p, "this project's store is already in the app store at " + owner, false
	case owner == "":
		return p, cwd + " has no .wipnote/ store to move", false
	case !p.inGit:
		p.code, p.src, p.rel = owner, filepath.Join(owner, ".wipnote"), ".wipnote"
		return p, "", true
	}
	// In a repo the main checkout's root store is the project's store. A linked
	// worktree holds a copy of it, and a store below the root is a second one. A
	// .wipnote with only runtime files is no store and stays where it is.
	if paths.HasStore(p.code) {
		p.src, p.rel = filepath.Join(p.code, ".wipnote"), ".wipnote"
		if top := checkoutTop(owner); owner != p.code && owner != top {
			p.note = fmt.Sprintf("%s holds a second store. wipnote moves the store at the repo's root and no longer reads the second one. Copy what you need from it by hand.", filepath.Join(owner, ".wipnote"))
		}
		return p, "", true
	}
	rel, rerr := filepath.Rel(checkoutTop(owner), owner)
	if rerr != nil || strings.HasPrefix(rel, "..") {
		return p, "cannot place " + owner + " inside its checkout", false
	}
	p.src, p.rel = filepath.Join(owner, ".wipnote"), filepath.Join(rel, ".wipnote")
	return p, "", true
}

// storeMoveStep is one step of a move. A dry run prints what it does, and a
// real run prints it and does it, so the two always list the same steps.
type storeMoveStep struct {
	what string
	do   func() error // nil for a step that only says what stays as it is
}

func runStoreMove(w io.Writer, dryRun, untrack bool) error {
	paths.ClearGitLocation()
	p, why, ok := planStoreMove()
	if !ok {
		return fmt.Errorf("store move: %s", why)
	}
	steps, err := storeMoveSteps(w, p, untrack)
	if err != nil {
		return fmt.Errorf("store move: %w", err)
	}
	if p.note != "" {
		fmt.Fprintln(w, p.note)
	}
	if p.owner != "" {
		fmt.Fprintf(w, "The store was already moved to %s.\n", p.owner)
	}
	if dryRun {
		fmt.Fprintln(w, "Dry run. The real run would do these steps:")
	}
	for _, s := range steps {
		fmt.Fprintf(w, "- %s\n", s.what)
		if dryRun || s.do == nil {
			continue
		}
		if err := s.do(); err != nil {
			return fmt.Errorf("store move: %w", err)
		}
	}
	if dryRun {
		fmt.Fprintln(w, "Nothing was changed.")
		return nil
	}
	fmt.Fprintln(w, "A wipnote process from before the move, such as the telemetry collector, can still write to the old folder. What it writes stays there. Run `wipnote store move` again to take in what is new.")
	return nil
}

// storeMoveSteps plans the run. It reads the store and git, and changes
// nothing, so a refusal here leaves everything as it was.
func storeMoveSteps(w io.Writer, p storeMovePlan, untrack bool) ([]storeMoveStep, error) {
	top := projectCheckout(w, p)
	storeDir := p.storeDir()
	folders, skipped := oldStoreFolders(top, p.rel, p.src)
	var steps []storeMoveStep
	if p.owner == "" {
		files, _, err := storeMoveFiles(p.src)
		if err != nil {
			return nil, err
		}
		steps = append(steps, storeMoveStep{
			what: fmt.Sprintf("copy %d file(s) from %s to %s, the store wipnote uses from then on", len(files), p.src, storeDir),
			do:   func() error { return moveStore(p) },
		})
		if !slices.Contains(folders, p.src) {
			folders = append([]string{p.src}, folders...)
		}
	}
	for _, folder := range folders {
		if _, _, err := storeMoveFiles(folder); err != nil {
			return nil, err
		}
		steps = append(steps, storeMoveStep{
			what: fmt.Sprintf("take in what the app store lacks from %s", folder),
			do:   func() error { return takeInStoreFiles(w, folder, storeDir) },
		})
	}
	for _, path := range skipped {
		steps = append(steps, storeMoveStep{what: fmt.Sprintf("leave %s alone, because only a real folder inside %s is read", path, top)})
	}
	if p.inGit {
		steps = append(steps, storeMoveStep{
			what: "drop the queued project commits whose files the app store holds",
			do:   func() error { dropHeldIntents(w, p); return nil },
		})
	}
	if untrack {
		more, err := untrackSteps(w, p, top)
		return append(steps, more...), err
	}
	if p.inGit {
		return append(steps, storeMoveStep{what: "leave the project's git index as it is"}), nil
	}
	return steps, nil
}

// moveStore copies the in-repo store into a new shadow root. Until the copy is
// complete the project keeps its old store.
func moveStore(p storeMovePlan) error {
	root, err := paths.MoveStoreToExternal(p.code, p.rel, func(storeDir string) error {
		if err := copyStore(p.src, storeDir); err != nil {
			return err
		}
		return seedStore(storeDir)
	})
	if err != nil {
		return err
	}
	// A collector that runs keeps its port. With its lease in the app store, a
	// launch after the move attaches to it and starts no second one.
	collector.AdoptSharedRecord(filepath.Dir(p.src), root)
	return nil
}
