package scratch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Retention is how long a saved draft outlives its work item, or its own last
// change when it has no item (owner decision).
const Retention = 30 * 24 * time.Hour

// PruneRequest says what to expire.
type PruneRequest struct {
	StoreDir  string
	Now       time.Time
	Retention time.Duration
	// DoneAt says when a work item was completed. done is false for an item
	// that is open or unknown. A done item with a zero time has no known date.
	DoneAt func(workItem string) (at time.Time, done bool)
	DryRun bool // report only, and change no file
}

// Prune removes the saved copies that are past retention, marks their rows
// expired and returns them. The manifest stays, so the list of what existed
// survives. It never touches a scratchpad. An error in one session does not
// stop the others.
func Prune(req PruneRequest) ([]Draft, error) {
	drafts, err := Drafts(req.StoreDir, Filter{})
	errs := []error{err}
	var out []Draft
	due := map[string]bool{}
	var sessions []string
	for _, d := range drafts {
		if !req.expires(d.Row) {
			continue
		}
		if req.DryRun {
			out = append(out, d)
		} else if !due[d.SessionID] {
			due[d.SessionID] = true
			sessions = append(sessions, d.SessionID)
		}
	}
	for _, id := range sessions {
		removed, err := req.pruneSession(id)
		out = append(out, removed...)
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

// pruneSession applies the rule again under the manifest lock, so a pin or a
// save made since the first look counts.
//
// The copy goes before its row is marked. A prune cut off between the two
// leaves a row that the next prune finishes, and never a copy with no row.
func (req PruneRequest) pruneSession(id string) (removed []Draft, err error) {
	dir, err := SessionDir(req.StoreDir, id)
	if err != nil {
		return nil, err
	}
	var errs []error
	err = Update(req.StoreDir, id, func(m *Manifest) error {
		for i := range m.Files {
			r := &m.Files[i]
			if !req.expires(*r) {
				continue
			}
			d, err := newDraft(req.StoreDir, *m, *r)
			if err == nil {
				err = removeCopy(dir, d.CopyPath)
			}
			if err != nil {
				errs = append(errs, err)
				continue
			}
			r.State, r.Saved, r.SkipReason = StateExpired, false, ""
			removed = append(removed, d)
		}
		return nil
	})
	return removed, errors.Join(append(errs, err)...)
}

// expires applies the retention rule to one row. Anything the rule cannot
// date is kept.
func (req PruneRequest) expires(r Row) bool {
	if !r.Saved || r.Pinned || r.State == StateExpired {
		return false
	}
	if len(r.WorkItems) == 0 {
		return req.past(r.Modified())
	}
	for _, item := range r.WorkItems {
		if at, done := req.DoneAt(item); !done || !req.past(at) {
			return false
		}
	}
	return true
}

func (req PruneRequest) past(t time.Time) bool {
	return !t.IsZero() && req.Now.Sub(t) > req.Retention
}

// removeCopy deletes one saved copy and the folders it leaves empty, up to
// the session's folder. A copy that is already gone is no error.
func removeCopy(sessionDir, path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("scratch: remove saved draft: %w", err)
	}
	for dir := filepath.Dir(path); dir != sessionDir; dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break // not empty
		}
	}
	return nil
}
