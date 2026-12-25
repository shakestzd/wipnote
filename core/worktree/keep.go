package worktree

import (
	"path/filepath"
	"strings"
)

// Guards are the caller's lookups for work that git cannot see. A nil lookup
// keeps nothing.
type Guards struct {
	// ItemStatus is the status of the work item id while it is unfinished,
	// else "".
	ItemStatus func(id string) string
	// BranchItems is the work items the store records for branch, whose name
	// may hold no id.
	BranchItems func(branch string) []string
	// WorkerHolding names the live delegate worker using the worktree at path,
	// or returns "".
	WorkerHolding func(path string) string
}

// held says why the guards keep the worktree, or "".
func (g Guards) held(e *Entry) string {
	if g.WorkerHolding != nil {
		if name := g.WorkerHolding(e.Path); name != "" {
			return "held by delegate worker " + name
		}
	}
	if id, status := g.unfinished(e); id != "" {
		return id + " is " + strings.ReplaceAll(status, "-", " ")
	}
	return ""
}

// unfinished is the first unfinished work item the worktree belongs to, with
// its status.
func (g Guards) unfinished(e *Entry) (id, status string) {
	if g.ItemStatus == nil {
		return "", ""
	}
	for _, id := range g.workItemIDs(e) {
		if status := g.ItemStatus(id); status != "" {
			return id, status
		}
	}
	return "", ""
}

// workItem is the work item to show for the worktree: the one that keeps it,
// else the first its names or the store give.
func (g Guards) workItem(e *Entry) string {
	if id, _ := g.unfinished(e); id != "" {
		return id
	}
	if ids := g.workItemIDs(e); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// workItemIDs is every work item id in the worktree's branch and folder name,
// then those the store records for the branch.
// An underscore ends an id too, though a regexp counts it as part of a word.
func (g Guards) workItemIDs(e *Entry) []string {
	name := e.Branch + " " + filepath.Base(e.Path)
	ids := workItemRe.FindAllString(strings.ReplaceAll(name, "_", " "), -1)
	if g.BranchItems != nil && e.Branch != "" {
		ids = append(ids, g.BranchItems(e.Branch)...)
	}
	return ids
}

// recheck reads the guards and then the checkout again just before a removal.
// The item that keeps the worktree can differ from the listed one, so it is set
// again too.
func recheck(e *Entry, load func() (Guards, error)) string {
	guards, err := load()
	if err != nil {
		return "guard check failed: " + firstLine(err.Error())
	}
	e.WorkItem = guards.workItem(e)
	if why := guards.held(e); why != "" {
		return why
	}
	branch, branchErr := git(e.Path, "symbolic-ref", "-q", "HEAD")
	head, headErr := git(e.Path, "rev-parse", "HEAD")
	if branchErr != nil || headErr != nil || branch != "refs/heads/"+e.Branch || head != e.Head {
		return "its branch or commit changed since the listing"
	}
	return ""
}

// deleteBranch deletes branch only while it is still at tip and no worktree
// has it checked out. It returns why the branch stays, or "". The checkout list
// is read as the last step before the delete. A git checkout run outside
// wipnote in that last instant is an accepted limit.
func deleteBranch(repoRoot, branch, tip string) string {
	list, err := git(repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return "git could not list the worktrees: " + firstLine(list)
	}
	for _, e := range parseWorktreeList(list) {
		if e.Branch == branch {
			return "another worktree has the branch checked out"
		}
	}
	// update-ref compares the old value, so a commit made since the check stays.
	if err := DeleteBranchAt(repoRoot, branch, tip); err != nil {
		return "the branch moved or git would not delete it: " + firstLine(err.Error())
	}
	// git branch -D drops these settings too; a branch without any is no error.
	_, _ = git(repoRoot, "config", "--local", "--remove-section", "branch."+branch)
	return ""
}
