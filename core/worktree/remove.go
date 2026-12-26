package worktree

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// remover removes the worktrees that clean listed as removable.
type remover struct {
	repoRoot, defaultRef, store string
	// linked is every linked worktree. An archive inside one would go with it.
	// The main checkout is not listed: a store there is a supported layout.
	linked []string
	load   func() (Guards, error)
}

// beforeRemoval is a test seam: it runs after the guards are read again.
var beforeRemoval = func() {}

// beforeLastCheck is a test seam: it runs after the archive was compared.
var beforeLastCheck = func() {}

// remove archives the ignored files of e's worktree and removes it. The checks
// that can lose work come last, so writing the archive widens no window.
func (r remover) remove(e *Entry) {
	archive, wrote, err := archiveIgnored(e.Path, r.store, r.linked)
	if err != nil {
		e.Removable, e.Reason = false, cannotArchive+firstLine(err.Error())
		return
	}
	why, lost := recheck(e, r.load), ""
	if why == "" {
		beforeRemoval()
		why, lost = r.removeAside(e, archive)
	}
	if why != "" {
		if e.Archive == "" && lost == "" {
			dropArchive(archive, wrote) // nothing is removed, so the copy is spare
		}
		e.Removable, e.Reason = false, joinWhy(why, lost)
		return
	}
	e.Action = "removed"
	if lost != "" {
		e.Action += " (" + lost + ")"
	}
	why = branchKeepReason(r.repoRoot, r.defaultRef, e.Branch, e.Head, ghMergedPR)
	if why == "" {
		why = deleteBranch(r.repoRoot, e.Branch, e.Head)
	}
	if why != "" {
		e.Action += " (branch kept: " + why + ")"
	}
}

// removeAside removes e's worktree and notes on e how far it got.
func (r remover) removeAside(e *Entry, archive string) (why, lost string) {
	o := removeAside(r.repoRoot, e.Path, &heldArchive{path: archive}, func(aside string) string { return movedSince(e, aside) })
	if o.begun {
		e.Archive = o.archive
		if o.why != "" {
			e.Action = "kept"
		}
	}
	if o.at != e.Path {
		e.Path, e.RelPath = o.at, relTo(r.repoRoot, o.at)
	}
	return o.why, o.lost
}

// asideResult is what removeAside did. why says why the worktree stays at the
// path at, or is "". Once begun is set git may have deleted some files, so
// archive, where their copy now is, must stay. lost says why that copy is not
// safe, or is "".
type asideResult struct {
	at, why, archive, lost string
	begun                  bool
}

// removeAside moves the worktree at path aside, checks it there and removes it.
// keepWhy is asked at the new path. The ignored files there must match held,
// whose path is "" when there were none. A nil held compares nothing, for a
// keepWhy that judges the ignored files itself.
// After the move a program that uses the old path cannot add a file to what is
// removed, and one that still has a file or folder open there keeps the worktree.
func removeAside(repoRoot, path string, held *heldArchive, keepWhy func(aside string) string) asideResult {
	o := asideResult{at: path}
	aside, err := setAside(repoRoot, path)
	if err != nil {
		o.why = "cannot move it aside: " + firstLine(err.Error())
		return o
	}
	if o.why = inUse(aside); o.why == "" {
		o.why = keepWhy(aside)
	}
	if held == nil {
		held = &heldArchive{}
	} else if o.why == "" {
		held.read, o.why = unarchived(aside, held.path)
	}
	if o.why == "" {
		err := removeManaged(repoRoot, aside, held.hold)
		if errors.Is(err, errArchiveLost) {
			o.why = cannotArchive + firstLine(err.Error())
		} else {
			o.begun = true
			o.archive, o.lost = held.settle()
			if err == nil {
				return o
			}
			o.why = "remove failed: " + firstLine(err.Error())
		}
	}
	if err := putBack(repoRoot, aside, path); err != nil {
		o.why += fmt.Sprintf("; it is now at %s: %s", aside, firstLine(err.Error()))
		o.at = aside
	}
	return o
}

// joinWhy joins two reasons, either of which may be empty.
func joinWhy(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "; " + b
}

// asideMark and random letters end the name setAside gives a worktree.
const asideMark = ".removing-"

// setAside moves the worktree at path to a new name in the same folder.
func setAside(repoRoot, path string) (string, error) {
	aside := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+asideMark+rand.Text()[:8])
	return aside, moveWorktree(repoRoot, path, aside)
}

// putBack undoes setAside. It fails when something new is at path, since git
// would move the worktree into that folder.
func putBack(repoRoot, aside, path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is in use again", path)
	}
	return moveWorktree(repoRoot, aside, path)
}

func moveWorktree(repoRoot, from, to string) error {
	if out, err := git(repoRoot, "worktree", "move", from, to); err != nil {
		return fmt.Errorf("git worktree move: %w: %s", err, out)
	}
	return nil
}
