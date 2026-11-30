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
