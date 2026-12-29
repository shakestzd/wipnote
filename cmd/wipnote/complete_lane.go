package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// wiRemoveLane is the --remove-lane flag of complete. set tells an explicit
// --remove-lane=false from no flag, since only the first beats the config key.
var wiRemoveLane struct{ on, set bool }

// laneRemovalHelp is the part of complete's help about --remove-lane, for the
// kinds that have the flag.
func laneRemovalHelp(typeName string) string {
	if !shouldAutocommitWorkitemArtifact(typeName) {
		return ""
	}
	return `

The item's lane worktree and branch stay unless you ask for their removal with
--remove-lane, or set remove_lane_on_complete to true in .wipnote/config.json.
--remove-lane=false beats the config key. A completion that a hook starts, such
as after a commit or a merge, keeps the lane, since nobody reads its output.

The removal loses nothing. The worktree stays when it has changes, edits hidden
by git's assume-unchanged or skip-worktree flags, untracked files or a git
operation in progress. It stays when git has it locked, when it is the current
folder, or when another program, another unfinished item or a live delegate
worker uses it.

A git-ignored file keeps the worktree too, and the output names some of them.
Only files with evidence that a tool makes them again do not count: those in a
node_modules folder beside a tracked package.json, .pyc files in __pycache__ and
an unedited .wipnote/.gitignore. Those are deleted with the worktree.

The branch goes when it has no commits of its own, or when its commits are in
the default branch, on a remote-tracking ref or in a merged GitHub pull request.
Its tip is first saved at refs/wipnote-archive/<branch>/<commit>. Starting the
item again brings a deleted branch back at the same commit, with its upstream.

The item is done whether or not the worktree could be removed. When it stays,
the output gives its path and the reason.`
}

type removeLaneConfig struct {
	RemoveLaneOnComplete bool `json:"remove_lane_on_complete"`
}

// wantsLaneRemoval reports whether the person asked for the lane to go: by the
// flag, else by the project config. The default is no, also for a config file
// that cannot be read.
func wantsLaneRemoval(projectDir string) bool {
	if wiRemoveLane.set {
		return wiRemoveLane.on
	}
	var cfg removeLaneConfig
	return paths.ReadProjectConfig(projectDir, &cfg) && cfg.RemoveLaneOnComplete
}

// removeLane removes the lane of an item that is now done, when the person asked
// for that. The item is done whatever happens here: a lane that cannot be removed
// is only reported. now prints the line at once, for a completion that stops
// before its report.
func (t *statusTransition) removeLane(now bool) {
	if t.status != "done" || !wantsLaneRemoval(filepath.Dir(t.dir)) {
		return
	}
	t.laneNote = removeItemLane(t.dir, t.id)
	if now && t.laneNote != "" {
		fmt.Println(t.laneNote)
	}
}

// removeItemLane removes the lane worktree of a completed item when that loses
// nothing, and returns the line to print: "" when the item has no lane left.
// It never fails the completion. The rules for edits, ignored files and the
// branch are those of worktree.RemoveIfDisposable.
func removeItemLane(wipnoteDir, itemID string) string {
	line, err := tryRemoveItemLane(wipnoteDir, itemID)
	if err != nil {
		line = "Lane worktree kept: " + err.Error()
	}
	if line == "" {
		return ""
	}
	return "  " + strings.Join(strings.Fields(line), " ")
}

func tryRemoveItemLane(wipnoteDir, itemID string) (string, error) {
	store := lane.NewStore(wipnoteDir)
	l, err := store.FindByItem(itemID)
	if errors.Is(err, lane.ErrNoLane) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	line, err := removeLaneUnderLocks(store, wipnoteDir, itemID)
	if err != nil {
		return "", fmt.Errorf("%s: %w", l.Item(itemID).Worktree, err)
	}
	return line, nil
}

// removeLaneUnderLocks takes the item lock and the worktrees lock, then removes
// the lane.
func removeLaneUnderLocks(store *lane.Store, wipnoteDir, itemID string) (string, error) {
	code := paths.CodeRoot(filepath.Dir(wipnoteDir))
	unlockItem, err := lane.LockItem(code, itemID)
	if err != nil {
		return "", fmt.Errorf("the item lock could not be taken: %w", err)
	}
	defer unlockItem()
	runs, err := runstore.New(filepath.Dir(wipnoteDir))
	if err != nil {
		return "", err
	}
	unlock, err := session.HoldWorktrees(runs)
	if err != nil {
		return "", fmt.Errorf("the worktrees lock could not be taken: %w", err)
	}
	defer unlock()
	return removeLockedLane(store, wipnoteDir, code, itemID)
}

// removeLockedLane does the work of removeLaneUnderLocks once both are held.
func removeLockedLane(store *lane.Store, wipnoteDir, code, itemID string) (string, error) {
	l, err := store.FindByItem(itemID)
	if err != nil {
		return "", err
	}
	entry := *l.Item(itemID)
	wt, err := lane.WorktreeAbs(code, entry.Worktree)
	if err != nil {
		return "", err
	}
	_, statErr := os.Stat(wt)
	if errors.Is(statErr, os.ErrNotExist) {
		if tip, err := worktree.BranchTip(code, entry.Branch); err == nil && tip == "" {
			return "", nil // removed before, nothing left to say
		}
	}
	kept := "Lane worktree kept: " + entry.Worktree + ": "
	use, why, err := laneKeepWhy(wipnoteDir, code, wt, entry)
	if err != nil {
		return "", err
	}
	if why != "" {
		return kept + why, nil
	}
	inUse := func() string {
		beforeLaneRecheck()
		why, err := laneInUse(wipnoteDir, entry, use.sharers)
		if err != nil {
			return err.Error()
		}
		return why
	}
	r := worktree.RemoveIfDisposable(code, use.dir, entry.Branch, entry.BaseSHA, inUse, noteTip(store, code, l.TrackID, entry))
	// The removal or delete can fail after the tip was noted, and the branch
	// can then move on. Clear it while the branch exists. If this write fails,
	// a start still ignores the tip of an existing branch.
	if tip, err := worktree.BranchTip(code, entry.Branch); err == nil && tip != "" {
		_ = store.NoteDeletedBranch(l.TrackID, itemID, "", "")
	}
	if r.Kept {
		return kept + r.Why, nil
	}
	return removedLaneLine(entry, r), nil
}

// noteTip records the tip of a branch that is about to be deleted. It runs
// before anything is removed, and if it fails the branch stays.
func noteTip(store *lane.Store, code, trackID string, entry models.LaneItem) func(worktree.Removal) error {
	upstream := worktree.Upstream(code, entry.Branch) // git forgets it with the branch
	return func(r worktree.Removal) error {
		if !r.Deleted {
			return nil
		}
		return store.NoteDeletedBranch(trackID, entry.ItemID, r.Tip, upstream)
	}
}

// removedLaneLine says that the lane's worktree is gone and what became of its
// branch.
func removedLaneLine(entry models.LaneItem, r worktree.Removal) string {
	line := "Lane worktree removed: " + entry.Worktree
	if r.BranchKept {
		line += "; branch " + entry.Branch + " kept at " + shortTip(r.Tip) + ": " + r.Why
	} else if r.Deleted {
		line += "; branch " + entry.Branch + " deleted, tip saved at " + worktree.SavedTipRef(entry.Branch, r.Tip)
	}
	return line
}

func shortTip(sha string) string {
	return sha[:min(len(sha), 12)]
}

// laneUse is a lane's folder with its symlinks resolved, which is what may be
// removed, and the other items the lane belongs to.
type laneUse struct {
	dir     string
	sharers []string
}

// laneKeepWhy says who still needs the lane, or "". These are the clean
// guard's checks that RemoveIfDisposable leaves to its caller. It also returns
// what the removal needs.
func laneKeepWhy(wipnoteDir, code, wt string, entry models.LaneItem) (use laneUse, why string, err error) {
	if why, err := laneInUse(wipnoteDir, entry, nil); err != nil || why != "" {
		return use, why, err
	}
	// git would remove what the link points to and leave the link.
	if info, err := os.Lstat(wt); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return use, "its folder is a symbolic link", nil
	}
	lanesDir, err := lane.WorktreeAbs(code, lane.WorktreesDir)
	if err != nil {
		return use, "", err
	}
	lanesDir, rootErr := filepath.EvalSymlinks(lanesDir)
	resolved, wtErr := filepath.EvalSymlinks(wt)
	if err := errors.Join(rootErr, wtErr); err != nil {
		return use, "its folder cannot be resolved: " + err.Error(), nil
	}
	if rel, err := filepath.Rel(lanesDir, resolved); err != nil || rel == "." || !filepath.IsLocal(rel) {
		return use, "it resolves to " + resolved + ", outside the lanes folder", nil
	}
	guards, err := worktreeGuards(wipnoteDir)
	if err != nil {
		return use, "", fmt.Errorf("guard check failed: %w", err)
	}
	if use.sharers, err = laneSharers(wipnoteDir, code, resolved, entry, guards); err != nil {
		return use, "", err
	}
	if why, err := laneInUse(wipnoteDir, entry, use.sharers); err != nil || why != "" {
		return use, why, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return use, "", fmt.Errorf("cannot tell the current folder: %w", err)
	}
	if within, known := dirWithin(cwd, resolved); within || !known {
		return use, "it is the current worktree", nil
	}
	if name := guards.WorkerHolding(resolved); name != "" {
		return use, "held by delegate worker " + name, nil
	}
	if locked, err := worktree.Locked(code, resolved); err != nil || locked {
		return use, "it is locked", err
	}
	use.dir = resolved
	return use, "", nil
}

// beforeLaneRecheck is a test seam: it runs when the lane is about to go.
var beforeLaneRecheck = func() {}

// laneInUse says that the item or one that shares its lane is unfinished now,
// or "". The completion wrote "done" before the locks were taken, and another
// item can start again at any time, so it reads the statuses from the store.
func laneInUse(wipnoteDir string, entry models.LaneItem, sharers []string) (string, error) {
	node, err := htmlparse.ParseFile(workitem.NodePath(wipnoteDir, entry.ItemID))
	if err != nil {
		return "", fmt.Errorf("cannot read the item's status: %w", err)
	}
	if status := string(node.Status); status != "done" {
		return "the item is " + status, nil
	}
	guards, err := worktreeGuards(wipnoteDir)
	if err != nil {
		return "", fmt.Errorf("guard check failed: %w", err)
	}
	// An item can be linked to the branch at any time too.
	for _, id := range slices.Concat(sharers, guards.BranchItems(entry.Branch)) {
		if status := guards.ItemStatus(id); id != entry.ItemID && status != "" {
			return id + " also uses it and is " + strings.ReplaceAll(status, "-", " "), nil
		}
	}
	return "", nil
}

// laneSharers lists the other items, finished or not, that the lane also
// belongs to: named by its branch or folder, recorded for the branch, or with a
// lane of that branch or folder.
func laneSharers(wipnoteDir, code, resolved string, entry models.LaneItem, guards worktree.Guards) ([]string, error) {
	var ids []string
	for _, id := range guards.WorkItemIDs(&worktree.Entry{Branch: entry.Branch, Path: resolved}) {
		if id != entry.ItemID {
			ids = append(ids, id)
		}
	}
	lanes, err := lane.NewStore(wipnoteDir).List()
	if err != nil {
		return nil, err
	}
	for _, l := range lanes {
		for _, it := range l.Items {
			if it.ItemID == entry.ItemID {
				continue
			}
			same := it.Branch == entry.Branch
			if !same {
				other, err := lane.WorktreeAbs(code, it.Worktree)
				if err == nil {
					_, err = os.Stat(other)
				}
				// A folder that does not exist is not this one. A finished item's
				// folder that cannot be read may be.
				if err != nil && !errors.Is(err, os.ErrNotExist) && guards.ItemStatus(it.ItemID) != "" {
					return nil, fmt.Errorf("cannot resolve the lane of %s: %w", it.ItemID, err)
				}
				unknown := err != nil && !errors.Is(err, os.ErrNotExist)
				same = unknown || sameDir(other, resolved) // one folder can have two spellings
			}
			if same {
				ids = append(ids, it.ItemID)
			}
		}
	}
	return ids, nil
}
