package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
	"github.com/shakestzd/wipnote/internal/gate"
)

// Linked workers need the project store and narrow Git write access.
func addCodexWorktreeRoots(opts *codexLaunchOpts, choice codexSandboxChoice) string {
	if os.Getenv(hooks.DelegateRunEnv) == "" || opts.WipnoteRoot == "" {
		return ""
	}
	writable := opts.SandboxMode != "read-only" && !choice.ReadOnly
	if opts.WorktreeRoot == "" {
		return ""
	}
	return addLinkedCheckoutRoots(opts, writable)
}

// The lock grant must never make the launcher choose a wider sandbox.
func addCodexLockRoot(opts *codexLaunchOpts, choice codexSandboxChoice) {
	if os.Getenv(hooks.DelegateRunEnv) == "" || opts.WipnoteRoot == "" || opts.Yolo || codexBypassesSandbox(opts.ExtraArgs) {
		return
	}
	if opts.SandboxMode == codexWorkspaceWrite || (opts.SandboxMode == "" && choice.WorkspaceWrite) {
		opts.WritableRoots = append(opts.WritableRoots, gate.CheckLockRoots(os.Stderr)...)
	}
}

func addLinkedCheckoutRoots(opts *codexLaunchOpts, writable bool) string {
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
	gitRoots, err := c.WorkerGitRoots(writable)
	if err != nil {
		return "wipnote: added no writable git folder (" + err.Error() + "), so this worker cannot commit."
	}
	opts.WritableRoots = append(opts.WritableRoots, gitRoots...)
	return ""
}
