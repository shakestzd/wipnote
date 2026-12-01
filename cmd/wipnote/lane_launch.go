package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/paths"
)

// laneWorktreeForLaunch returns the lane worktree of the first of ids that
// has a live lane entry. It re-enters the lane, so the worktree exists and is
// checked out on the item's branch. ok is false when no id has an entry: the
// launcher then keeps its legacy track or feature worktree. Managed launches
// must not put an item with a lane on the shared track branch, where it would
// mix with other items' work (feat-7e33d2ab review). A store that cannot be
// resolved or read is an error, not "no lane", so the launch stops instead of
// guessing (re-review).
//
// Each id is decided by lane.Reenter under the item lock. It waits for a
// start of the same item, never cuts a lane and ignores the pending marker,
// so a launcher cannot cut a lane for a start that rolls back, or miss one a
// start is opening (fourth review).
func laneWorktreeForLaunch(w io.Writer, ids ...string) (string, bool, error) {
	if !anyID(ids) {
		return "", false, nil
	}
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return "", false, fmt.Errorf("find the lane for %s: %w", strings.Join(nonEmpty(ids), ", "), err)
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		laneLaunchWindow()
		res, err := lane.Reenter(paths.CodeRoot(filepath.Dir(dir)), dir, id, w)
		switch {
		case errors.Is(err, lane.ErrNotBound), errors.Is(err, lane.ErrNoRepo):
			continue
		case err != nil:
			return "", false, err
		}
		return res.AbsWorktree(), true, nil
	}
	return "", false, nil
}

// laneLaunchWindow runs in the launcher before it takes the item's lane lock,
// so a test can play a start in that window. Production code never sets it.
var laneLaunchWindow = func() {}

func anyID(ids []string) bool { return len(nonEmpty(ids)) > 0 }

func nonEmpty(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

// startForLaunch runs start for id, as a launcher does before it picks its
// work folder, and returns the absolute path, in this repository, of the
// lane worktree this start opened. It returns "" when the item had an entry
// before, still has none, or the store or the repository cannot be read.
//
// A start now creates the item's lane worktree, so the launcher's later
// lookup re-enters it and reports a reused worktree. Without this value the
// launcher skipped copying the main checkout's edits into the new worktree,
// which a fresh worktree got before lanes existed (feat-7e33d2ab review). An
// unreadable store counts as "not opened", so a launch never copies edits
// into a worktree that may already hold work.
func startForLaunch(id string, start func(string) error) (string, error) {
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return "", start(id)
	}
	store := lane.NewStore(dir)
	_, before := store.FindByItem(id)
	if err := start(id); err != nil {
		return "", err
	}
	if !errors.Is(before, lane.ErrNoLane) {
		return "", nil
	}
	l, err := store.FindByItem(id)
	if err != nil {
		return "", nil
	}
	abs, err := lane.WorktreeAbs(paths.CodeRoot(filepath.Dir(dir)), l.Item(id).Worktree)
	if err != nil {
		return "", nil
	}
	return abs, nil
}

// isOpenedLane reports whether workDir is the worktree startForLaunch said
// the start opened. It compares both paths with symlinks resolved. A suffix
// match took an explicit worktree in another repository whose path ended
// the same way for the new lane, and the launch applied main's edits there
// (feat-7e33d2ab tenth review).
func isOpenedLane(workDir, openedAbs string) bool {
	if openedAbs == "" || workDir == "" {
		return false
	}
	a, errA := filepath.EvalSymlinks(workDir)
	b, errB := filepath.EvalSymlinks(openedAbs)
	return errA == nil && errB == nil && a == b
}
