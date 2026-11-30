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
// has a lane entry. It re-enters the lane, so the worktree exists and is
// checked out on the item's branch. ok is false when the store answers and
// holds no entry for any id: the launcher then keeps its legacy track or
// feature worktree. Managed launches must not put an item with a lane on the
// shared track branch, where it would mix with other items' work
// (feat-7e33d2ab review). A store that cannot be resolved is an error, not
// "no lane", so the launch stops instead of guessing (re-review).
func laneWorktreeForLaunch(w io.Writer, ids ...string) (string, bool, error) {
	if !anyID(ids) {
		return "", false, nil
	}
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return "", false, fmt.Errorf("find the lane for %s: %w", strings.Join(nonEmpty(ids), ", "), err)
	}
	store := lane.NewStore(dir)
	for _, id := range ids {
		if id == "" {
			continue
		}
		l, err := store.FindByItem(id)
		if errors.Is(err, lane.ErrNoLane) {
			continue
		}
		if err != nil {
			return "", false, err
		}
		res, err := lane.Open(lane.OpenRequest{
			RepoRoot:   paths.CodeRoot(filepath.Dir(dir)),
			WipnoteDir: dir,
			LaneID:     l.TrackID,
			ItemID:     id,
			Kind:       l.Item(id).Kind,
		}, w)
		if err != nil {
			return "", false, err
		}
		return res.AbsWorktree(), true, nil
	}
	return "", false, nil
}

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
