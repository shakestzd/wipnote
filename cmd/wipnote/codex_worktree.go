package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
)

// addCodexWorktreeRoots adds the folders a delegate worker in a linked
// worktree must write outside its checkout (feat-5f366a39): the project's
// store and, narrowly, git's (see worktree.WorkerGitRoots). Codex's
// workspace-write sandbox covers neither. It returns a note when it leaves
// something out. resolveCodexWritableRoots still drops every root for a
// read-only choice.
func addCodexWorktreeRoots(opts *codexLaunchOpts) string {
	if os.Getenv(hooks.DelegateRunEnv) == "" || opts.WorktreeRoot == "" || opts.WipnoteRoot == "" {
		return ""
	}
	c, err := worktree.LinkedCheckout(paths.CodeRoot(opts.WipnoteRoot), opts.WorktreeRoot)
	switch {
	case errors.Is(err, worktree.ErrNotLinked):
		return ""
	case err != nil:
		return "wipnote: added no writable folder for " + opts.WorktreeRoot + " (" + err.Error() + "), so this worker cannot write the store or commit."
	}
	// -C moves Codex's writable folder, so these grants would go to a worker
	// that runs somewhere else.
	for _, cd := range codex.ChangeDirs(opts.ExtraArgs) {
		dir := cd
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(opts.WorktreeRoot, dir)
		}
		if rel, err := filepath.Rel(c.Top, resolvedPath(dir)); err != nil || !filepath.IsLocal(rel) {
			return "wipnote: added no writable folder, because -C " + cd + " leaves the worker's checkout."
		}
	}
	// execCodex has already added an external store.
	if !paths.IsExternalStore(opts.WipnoteRoot) {
		opts.WritableRoots = append(opts.WritableRoots, resolvedPath(filepath.Join(opts.WipnoteRoot, ".wipnote")))
	}
	if c.Top != resolvedPath(opts.WorktreeRoot) {
		opts.WritableRoots = append(opts.WritableRoots, c.Top)
	}
	gitRoots, err := c.WorkerGitRoots(!readCodexSandboxChoice(*opts).ReadOnly)
	if err != nil {
		return "wipnote: added no writable git folder (" + err.Error() + "), so this worker cannot commit."
	}
	opts.WritableRoots = append(opts.WritableRoots, gitRoots...)
	return ""
}
