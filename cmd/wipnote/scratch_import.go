package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/core/worktree"
)

func scratchImportCmd() *cobra.Command {
	var project string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Save drafts from scratchpads that already exist",
		Long: `Finds the scratchpads of the sessions this project knows and saves their
authored drafts, with the same size and secret checks as the automatic pass.
Run it once after install: a later session saves its own drafts.

It looks in the folders that Claude Code names for this project or one of its
worktrees, under /tmp/claude-<uid> or $CLAUDE_CODE_TMPDIR/claude-<uid>. An
imported draft has no work item.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := importStore(project)
			if err != nil {
				return err
			}
			im := scratchImport{store: store, dryRun: dryRun, out: cmd.OutOrStdout(), warn: cmd.ErrOrStderr()}
			return im.run()
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "the project folder (default: the current project)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list the drafts and write nothing")
	return cmd
}

// importStore is the store of the named project, or of the current one.
func importStore(project string) (string, error) {
	if project == "" {
		return findExistingWipnoteDir()
	}
	owner, err := paths.ResolveProjectDir(paths.ProjectDirOptions{ExplicitDir: project})
	if err != nil {
		return "", fmt.Errorf("no wipnote store for --project %q", project)
	}
	return filepath.Join(owner, ".wipnote"), nil
}

type scratchImport struct {
	store     string
	dryRun    bool
	out, warn io.Writer
}

func (im scratchImport) run() error {
	temp := scratch.ClaudeTempDir(os.Getenv("CLAUDE_CODE_TMPDIR"), os.Getuid())
	root := paths.CodeRoot(filepath.Dir(im.store))
	linked, _ := worktree.Paths(root) // none outside a git repo
	folders, err := scratch.ProjectFolders(temp, root, linked)
	if err != nil {
		return err
	}
	recorded, err := scratch.LoadAll(im.store)
	if err != nil {
		fmt.Fprintf(im.warn, "warning: %v\n", err)
	}
	pads := map[string][]string{}
	for _, id := range im.knownSessions() {
		pads[id] = scratch.Locate(folders, id)
	}
	for _, m := range recorded {
		pads[m.SessionID] = nil
		if fi, err := os.Stat(m.ScratchpadDir); err == nil && fi.IsDir() {
			pads[m.SessionID] = []string{m.ScratchpadDir}
		}
	}
	return im.report(temp, pads)
}

// report imports each session that has a scratchpad, then names those without.
func (im scratchImport) report(temp string, pads map[string][]string) error {
	saved, found := 0, 0
	var missing []string
	var failed error
	for _, id := range slices.Sorted(maps.Keys(pads)) {
		if len(pads[id]) == 0 {
			missing = append(missing, id)
			continue
		}
		found++
		n, err := im.session(id, pads[id])
		if err != nil {
			fmt.Fprintf(im.warn, "warning: session %s: %v\n", id, err)
			failed = fmt.Errorf("not every scratchpad was imported")
		}
		saved += n
	}
	switch {
	case found == 0:
		fmt.Fprintf(im.out, "No scratchpad of a known session under %s. Nothing was written.\n", temp)
	case im.dryRun:
		fmt.Fprintf(im.out, "Would save %d draft(s) from %d scratchpad(s). Nothing was written.\n", saved, found)
	default:
		fmt.Fprintf(im.out, "Saved %d draft(s) from %d scratchpad(s).\n", saved, found)
	}
	if len(missing) > 0 {
		fmt.Fprintf(im.out, "\nSessions with no scratchpad (removed, or never made): %d\n  %s\n", len(missing), strings.Join(missing, "\n  "))
	}
	return failed
}

// session imports one scratchpad. A manifest records one scratchpad, so when a
// session has files in two, the second is named and left alone.
func (im scratchImport) session(id string, pads []string) (int, error) {
	if !im.dryRun {
		// As in the Stop hook: the store must ignore scratch/ first.
		worktree.EnsureWipnoteGitignore(filepath.Dir(im.store))
	}
	res, err := scratch.Import(scratch.Request{StoreDir: im.store, SessionID: id, ScratchpadDir: pads[0], DryRun: im.dryRun})
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(im.out, "%s: saved %d, skipped %d\n", id, res.Saved, res.Skipped)
	for _, d := range res.Drafts {
		fmt.Fprintf(im.out, "  %s\n", draftName(d))
	}
	for _, p := range pads[1:] {
		fmt.Fprintf(im.out, "  not imported, a second scratchpad of this session: %s\n", p)
	}
	if res.Failed > 0 {
		return res.Saved, fmt.Errorf("%d draft(s) could not be read or copied", res.Failed)
	}
	return res.Saved, nil
}

// knownSessions are the ids in the store's sessions folder and its session
// ledger. The ledger outlives the folder, which retention clears.
func (im scratchImport) knownSessions() []string {
	ids, err := sessionledger.NewStore(im.store).SessionIDs()
	if err != nil {
		fmt.Fprintf(im.warn, "warning: session ledger: %v\n", err)
		ids = map[string]bool{}
	}
	entries, _ := os.ReadDir(filepath.Join(im.store, "sessions"))
	for _, d := range entries {
		if name, isPage := strings.CutSuffix(d.Name(), ".html"); d.IsDir() || isPage {
			ids[name] = true
		}
	}
	return slices.Sorted(maps.Keys(ids))
}
