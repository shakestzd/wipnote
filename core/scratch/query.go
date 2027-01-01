package scratch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Draft is one manifest row with the session it belongs to.
type Draft struct {
	Row
	SessionID     string
	ScratchpadDir string
	CopyPath      string // the saved copy in the store, or "" when there is none
}

// Original is the path the file had in the scratchpad.
func (d Draft) Original() string {
	return filepath.Join(d.ScratchpadDir, filepath.FromSlash(d.Path))
}

// Modified is when the file last changed, or the zero time when the row does
// not say.
func (r Row) Modified() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, r.MTime)
	return t
}

// Filter selects rows. An empty field matches every row.
type Filter struct {
	SessionID string
	WorkItem  string
}

// Drafts returns the matching rows of the store's manifests, saved or not,
// newest first. A damaged manifest or row is left out and named in the error,
// so the error can come with rows.
func Drafts(storeDir string, f Filter) ([]Draft, error) {
	manifests, err := readManifests(storeDir, f.SessionID)
	errs := []error{err}
	var out []Draft
	for _, m := range manifests {
		for _, r := range m.Files {
			if f.WorkItem != "" && !slices.Contains(r.WorkItems, f.WorkItem) {
				continue
			}
			d, err := newDraft(storeDir, m, r)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b Draft) int { return b.Modified().Compare(a.Modified()) })
	return out, errors.Join(errs...)
}

// newDraft is row r of m with its paths.
func newDraft(storeDir string, m Manifest, r Row) (Draft, error) {
	dir, err := SessionDir(storeDir, m.SessionID)
	if err != nil {
		return Draft{}, err
	}
	path, err := copyPath(dir, r.Path)
	if err != nil {
		return Draft{}, err
	}
	d := Draft{Row: r, SessionID: m.SessionID, ScratchpadDir: m.ScratchpadDir}
	if r.Saved {
		d.CopyPath = path
	}
	return d, nil
}

// copyPath is where the saved copy of the slash-separated rel lives. It
// refuses a path that leaves the session's folder.
func copyPath(sessionDir, rel string) (string, error) {
	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("scratch: %s: row path %q leaves the session folder", filepath.Base(sessionDir), rel)
	}
	return filepath.Join(sessionDir, "files", local), nil
}

// readManifests loads the manifest of one session, or of every session when
// sessionID is "". A session with no manifest is left out. A manifest that
// cannot be read is named in the error and does not hide the others.
func readManifests(storeDir, sessionID string) ([]Manifest, error) {
	ids := []string{sessionID}
	if sessionID == "" {
		entries, err := os.ReadDir(filepath.Join(storeDir, "scratch"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("scratch: list sessions: %w", err)
		}
		ids = ids[:0]
		for _, e := range entries {
			if e.IsDir() && SafeSessionID(e.Name()) {
				ids = append(ids, e.Name())
			}
		}
	}
	var out []Manifest
	var errs []error
	for _, id := range ids {
		m, err := Load(storeDir, id)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("session %s: %w", id, err))
		case m.Version != 0: // a missing manifest loads as the zero value
			m.SessionID = id
			out = append(out, m)
		}
	}
	return out, errors.Join(errs...)
}

// UnsavedReason says why the row has no saved copy, or is "" when it has one.
func (r Row) UnsavedReason() string {
	switch {
	case r.Saved:
		return ""
	case r.State == StateExpired:
		return StateExpired
	}
	return r.SkipReason
}

// Read returns the saved copy. With no copy, the error names the original path.
func (d Draft) Read() ([]byte, error) {
	if !d.Saved {
		return nil, fmt.Errorf("%q has no saved copy (%s); its original path is %q", d.Path, d.UnsavedReason(), d.Original())
	}
	data, err := os.ReadFile(d.CopyPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the saved copy of %q is missing from the store; its original path is %q", d.Path, d.Original())
	}
	return data, err
}
