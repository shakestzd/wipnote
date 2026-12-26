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

// removeAside moves the worktree aside, checks it there and removes it. It
// returns why the worktree stays, or "", and lost, why its archive is not safe.
// After the move a program that uses the old path cannot add a file to what is
// removed, and one that still has a file or folder open there keeps the worktree.
func (r remover) removeAside(e *Entry, archive string) (why, lost string) {
	aside, err := setAside(r.repoRoot, e.Path)
	if err != nil {
		return "cannot move it aside: " + firstLine(err.Error()), ""
	}
	held := heldArchive{path: archive}
	if why = inUse(aside); why == "" {
		why = movedSince(e, aside)
	}
	if why == "" {
		held.read, why = unarchived(aside, archive)
	}
	if why == "" {
		err := removeManaged(r.repoRoot, aside, held.hold)
		if errors.Is(err, errArchiveLost) {
			why = cannotArchive + firstLine(err.Error())
		} else {
			// Git may have deleted files even when it failed, so the archive stays.
			e.Archive, lost = held.settle()
			if err == nil {
				return "", lost
			}
			e.Action, why = "kept", "remove failed: "+firstLine(err.Error())
		}
	}
	if err := putBack(r.repoRoot, aside, e.Path); err != nil {
		why += fmt.Sprintf("; it is now at %s: %s", aside, firstLine(err.Error()))
		e.Path, e.RelPath = aside, relTo(r.repoRoot, aside)
	}
	return why, lost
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
