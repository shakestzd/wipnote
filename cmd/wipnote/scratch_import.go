package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/spf13/cobra"
)

func scratchImportCmd() *cobra.Command {
	var project string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Save drafts from scratchpads that already exist",
		Long: `Save drafts from the scratchpads of sessions that the store knows. Run it once
after an install: from then on each turn saves its own drafts.

It reads only temp folders named for this project or one of its worktrees, and
only for a session id in the store. It applies the same guards as a normal save,
with no time or file-count limit. An imported draft has no work item.

CLAUDE_CODE_TMPDIR replaces the temp root when it is set.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			storeDir, err := importStoreDir(project)
			if err != nil {
				return err
			}
			return runScratchImport(cmd, storeDir, dryRun)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "the project to import for (default: the current one)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list the drafts and write nothing")
	return cmd
}

// importStoreDir is the store of project, or of the current project.
func importStoreDir(project string) (string, error) {
	if project == "" {
		return findExistingWipnoteDir()
	}
	abs, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	root, err := paths.ResolveProjectDir(paths.ProjectDirOptions{ExplicitDir: abs})
	if err != nil {
		return "", fmt.Errorf("--project %q has no wipnote store", project)
	}
	return filepath.Join(root, ".wipnote"), nil
}

func runScratchImport(cmd *cobra.Command, storeDir string, dryRun bool) error {
	out := cmd.OutOrStdout()
	req := scratch.LocateRequest{
		StoreDir: storeDir, TempRoot: scratch.TempRoot(), UID: os.Getuid(),
		Folders: sessionFolders(paths.CodeRoot(filepath.Dir(storeDir))),
	}
	locs, err := scratch.Locate(req)
	errs := []error{err}
	pass, verb := scratch.Import, "Saved"
	if dryRun {
		pass, verb = scratch.Preview, "Would save"
	} else if hasScratchpad(locs) {
		// An older release may have written the store's ignore file: it must
		// list scratch/ before any draft lands there.
		worktree.EnsureWipnoteGitignore(filepath.Dir(storeDir))
	}
	saved, gone := 0, 0
	for _, l := range locs {
		if l.Dir == "" {
			gone++
			fmt.Fprintf(out, "%s: scratchpad gone\n", l.SessionID)
			continue
		}
		res, err := pass(scratch.Request{StoreDir: storeDir, SessionID: l.SessionID, ScratchpadDir: l.Dir})
		if err != nil {
			errs = append(errs, fmt.Errorf("session %s: %w", l.SessionID, err))
			continue
		}
		saved += res.Saved
		printImported(out, l, res, dryRun)
	}
	fmt.Fprintf(out, "%s %d draft(s) from %d session(s). Scratchpad gone for %d. Looked in %s.\n",
		verb, saved, len(locs)-gone, gone, printableName(req.UserDir()))
	return errors.Join(errs...)
}

func hasScratchpad(locs []scratch.Location) bool {
	for _, l := range locs {
		if l.Dir != "" {
			return true
		}
	}
	return false
}

func printImported(out io.Writer, l scratch.Location, res scratch.Result, dryRun bool) {
	verb := "saved"
	if dryRun {
		verb = "would save"
	}
	fmt.Fprintf(out, "%s: %s %d, skipped %d\n", l.SessionID, verb, res.Saved, res.Skipped)
	for _, p := range res.Drafts {
		fmt.Fprintf(out, "  %s\n", printableName(p))
	}
	for _, dir := range l.Others {
		fmt.Fprintf(out, "  not read, an older scratchpad of this session: %s\n", printableName(dir))
	}
}

// sessionFolders are the folders a session of this project can have run in:
// the project as named and as resolved, and each git worktree.
func sessionFolders(codeRoot string) []string {
	out := []string{codeRoot}
	if real, err := filepath.EvalSymlinks(codeRoot); err == nil && real != codeRoot {
		out = append(out, real)
	}
	trees, err := worktree.ListWorktrees(codeRoot, codeRoot)
	if err != nil {
		return out // not a git project
	}
	for _, t := range trees {
		out = append(out, t.Path)
	}
	return out
}
