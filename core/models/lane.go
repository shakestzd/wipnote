package models

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// LaneState is the lifecycle state of a lane: one record per track.
type LaneState string

const (
	LaneOpen      LaneState = "open"
	LaneLanded    LaneState = "landed"
	LaneAbandoned LaneState = "abandoned"
)

// LandStage is how far one lane item has got toward the default branch. The
// empty stage means the item has not started to land.
type LandStage string

const (
	LandStageNone      LandStage = ""
	LandStageGate      LandStage = "gate"
	LandStagePushed    LandStage = "pushed"
	LandStagePR        LandStage = "pr"
	LandStageReview    LandStage = "review"
	LandStageCI        LandStage = "ci"
	LandStageApproved  LandStage = "approved"
	LandStageMerged    LandStage = "merged"
	LandStageCompleted LandStage = "completed"
)

// AuthorRun names one harness and model that wrote commits for an item.
type AuthorRun struct {
	Harness string `json:"harness"`
	Model   string `json:"model,omitempty"`
}

// LaneReview is the review verdict recorded against one reviewed SHA.
type LaneReview struct {
	Reviewer string `json:"reviewer"`
	SHA      string `json:"sha"`
	Verdict  string `json:"verdict"`
}

// LaneItem is one active work item in a lane. Each item has its own branch and
// worktree, cut from the default branch, so no item branch holds another item.
type LaneItem struct {
	ItemID string `json:"item_id"`
	Kind   string `json:"kind,omitempty"`
	Branch string `json:"branch"`
	// Worktree is relative to the repo root, so each host resolves it; the
	// store holds no absolute host path.
	Worktree    string      `json:"worktree"`
	BaseRef     string      `json:"base_ref,omitempty"`
	BaseSHA     string      `json:"base_sha,omitempty"`
	PullRequest int         `json:"pull_request,omitempty"`
	AuthorRuns  []AuthorRun `json:"author_runs,omitempty"`
	LandStage   LandStage   `json:"land_stage,omitempty"`
	Review      *LaneReview `json:"review,omitempty"`
	StartedAt   time.Time   `json:"started_at"`
	// RollingBack is set while a failed start undoes this entry's branch and
	// worktree. The next start of the item finishes that cleanup before it
	// opens a lane, so a half-done rollback never leaves a live entry for a
	// deleted branch (feat-7e33d2ab fourth review).
	RollingBack bool `json:"rolling_back,omitempty"`
	// RestorePending is set on an entry marked RollingBack when rollback
	// deleted its branch, found that a worktree had checked it out, and could
	// not put the ref back. A later start sees no ref and would take the entry
	// for one with nothing left to undo, so every retry first puts the ref
	// back at BaseSHA, and only a ref that is back clears this flag
	// (feat-7e33d2ab seventh review).
	RestorePending bool `json:"restore_pending,omitempty"`
	// DeletedTip is the commit the branch was at when completion deleted it.
	// A later start recreates the branch there, not at BaseSHA. It is set only
	// while the branch is gone. Limit: an older wipnote that rewrites the lane
	// record drops this field, and a later start then uses BaseSHA.
	DeletedTip string `json:"deleted_tip,omitempty"`
	// DeletedUpstream is the ref that the deleted branch tracked, if any. It
	// is set and cleared with DeletedTip.
	DeletedUpstream string `json:"deleted_upstream,omitempty"`
}

// Lane is the record for one track: which branch and worktree each of its
// active items lives on. A trackless item gets a lane keyed by its own id.
type Lane struct {
	TrackID string     `json:"track_id"`
	State   LaneState  `json:"state"`
	Items   []LaneItem `json:"items"`
	// Explicit is true when `wipnote lane open <track>` made or opened the
	// record on purpose. A failed start never deletes such a record.
	Explicit bool `json:"explicit,omitempty"`
	// Pending lists items whose start skipped the lane because the repo had
	// no commit yet. Only such an item opens a lane when it is started again
	// while in progress; an in-progress item with no entry and no marker was
	// started before lanes existed and keeps its branch.
	Pending   []string  `json:"pending,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Item returns the entry for itemID, or nil when the lane has none.
func (l *Lane) Item(itemID string) *LaneItem {
	for i := range l.Items {
		if l.Items[i].ItemID == itemID {
			return &l.Items[i]
		}
	}
	return nil
}

// ItemBranch is an item's branch name where ids may appear in git:
// <kind>/<item-id>. gitlink.BranchName picks the name where they may not.
func ItemBranch(kind, itemID string) string { return kind + "/" + itemID }

// Validate rejects a lane that would put a host path in the store or that
// lacks the fields every reader relies on.
func (l *Lane) Validate() error {
	if strings.TrimSpace(l.TrackID) == "" {
		return fmt.Errorf("lane: empty track id")
	}
	switch l.State {
	case LaneOpen, LaneLanded, LaneAbandoned:
	default:
		return fmt.Errorf("lane %s: invalid state %q", l.TrackID, l.State)
	}
	for _, it := range l.Items {
		if it.ItemID == "" || it.Branch == "" {
			return fmt.Errorf("lane %s: item entry needs an id and a branch", l.TrackID)
		}
		if err := ValidateRepoRelative(it.Worktree); err != nil {
			return fmt.Errorf("lane %s item %s: %w", l.TrackID, it.ItemID, err)
		}
	}
	return nil
}

// ValidateRepoRelative rejects an absolute path or one that climbs out of the
// repo root. Lane worktree paths must resolve the same on every host.
func ValidateRepoRelative(p string) error {
	if p == "" {
		return fmt.Errorf("empty worktree path")
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || filepath.VolumeName(p) != "" {
		return fmt.Errorf("worktree path %q is absolute; the store holds repo-relative paths only", p)
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("worktree path %q leaves the repo root", p)
	}
	return nil
}

// IsPending reports whether itemID carries a lane pending marker.
func (l *Lane) IsPending(itemID string) bool {
	for _, id := range l.Pending {
		if id == itemID {
			return true
		}
	}
	return false
}

// ClearPending removes itemID's pending marker and reports whether it had one.
func (l *Lane) ClearPending(itemID string) bool {
	var kept []string
	for _, id := range l.Pending {
		if id != itemID {
			kept = append(kept, id)
		}
	}
	had := len(kept) != len(l.Pending)
	l.Pending = kept
	return had
}
