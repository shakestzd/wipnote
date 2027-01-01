package scratch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Retention is how long a saved draft stays after its work items are done, or
// after its own file time when it has no item (owner decision).
const Retention = 30 * 24 * time.Hour

// PruneRequest says which store to prune and how to read a work item.
type PruneRequest struct {
	StoreDir string
	Now      time.Time
	DryRun   bool // list only: change no file
	// Completed returns when the item was completed. It returns false for an
	// item that is open, unknown, or has no completion date: its drafts stay.
	Completed func(item string) (time.Time, bool)
}

// Prune removes the saved copies that are past Retention and marks their rows
// expired. It returns the drafts it removed, or would remove in a dry run.
// A session it cannot prune goes into the error and does not stop the others.
func Prune(req PruneRequest) ([]Draft, error) {
	all, err := LoadAll(req.StoreDir)
	errs := []error{err}
	var gone []Draft
	for _, m := range all {
		due := req.due(m)
		if !req.DryRun && len(due) > 0 {
			due, err = req.expire(m.SessionID)
			errs = append(errs, err)
		}
		gone = append(gone, due...)
	}
	return gone, errors.Join(errs...)
}

// due are the drafts of m that are past retention.
func (req PruneRequest) due(m Manifest) []Draft {
	var out []Draft
	for _, d := range m.Drafts(req.StoreDir) {
		if !d.Pinned && req.past(d.Row) {
			out = append(out, d)
		}
	}
	return out
}

// past reports whether retention ran out for r: for each of its items, or for
// its file time when it has none. A date that is missing never runs out.
func (req PruneRequest) past(r Row) bool {
	limit := req.Now.Add(-Retention)
	if len(r.WorkItems) == 0 {
		at := r.ModTime()
		return !at.IsZero() && at.Before(limit)
	}
	for _, item := range r.WorkItems {
		at, done := req.Completed(item)
		if !done || at.IsZero() || !at.Before(limit) {
			return false
		}
	}
	return true
}

// expire removes one session's due copies. It chooses them again under the
// manifest lock, because a pass or a keep may have changed a row since. The
// copy goes first: if the manifest write then fails, the next prune finds the
// copy missing and marks the row.
func (req PruneRequest) expire(sessionID string) ([]Draft, error) {
	var gone []Draft
	var errs []error
	err := Update(req.StoreDir, sessionID, func(m *Manifest) error {
		m.SessionID = sessionID
		for _, d := range req.due(*m) {
			if err := os.Remove(d.StorePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, fmt.Errorf("scratch: remove draft: %w", err))
				continue
			}
			removeEmptyParents(d.StorePath)
			m.markExpired(d.Path)
			gone = append(gone, d)
		}
		return nil
	})
	return gone, errors.Join(append(errs, err)...)
}

// markExpired keeps the row and its hash, so the list of what existed
// survives and capture never saves the same content again.
func (m *Manifest) markExpired(path string) {
	for i := range m.Files {
		if m.Files[i].Path == path {
			m.Files[i].Saved, m.Files[i].State = false, StateExpired
		}
	}
}

// removeEmptyParents drops the folders a removed copy leaves empty. os.Remove
// refuses a folder that has an entry, so it ends at the latest at the session
// folder, which holds the manifest.
func removeEmptyParents(copyPath string) {
	for dir := filepath.Dir(copyPath); os.Remove(dir) == nil; {
		dir = filepath.Dir(dir)
	}
}
