package scratch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Draft is one saved copy in the store.
type Draft struct {
	Row
	SessionID string
	StorePath string // absolute path of the copy
}

// LoadAll reads the manifest of every session in the store, by session id. A
// manifest that cannot be read goes into the error and does not hide the
// others, so a caller can use both results.
func LoadAll(storeDir string) ([]Manifest, error) {
	entries, err := os.ReadDir(filepath.Join(storeDir, "scratch"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scratch: list sessions: %w", err)
	}
	var all []Manifest
	var errs []error
	for _, d := range entries {
		if !d.IsDir() || !SafeSessionID(d.Name()) {
			continue
		}
		m, err := Load(storeDir, d.Name())
		if err != nil {
			errs = append(errs, fmt.Errorf("session %s: %w", d.Name(), err))
			continue
		}
		if m.Version == 0 {
			continue // a folder with no manifest yet
		}
		m.SessionID = d.Name()
		all = append(all, m)
	}
	return all, errors.Join(errs...)
}

// Drafts are the rows of m that have a saved copy.
func (m Manifest) Drafts(storeDir string) []Draft {
	var out []Draft
	for _, r := range m.Files {
		if !r.HasCopy() {
			continue
		}
		if path, err := CopyPath(storeDir, m.SessionID, r.Path); err == nil {
			out = append(out, Draft{Row: r, SessionID: m.SessionID, StorePath: path})
		}
	}
	return out
}

// Unsaved are the rows of m that have no saved copy.
func (m Manifest) Unsaved() []Row {
	var out []Row
	for _, r := range m.Files {
		if !r.HasCopy() {
			out = append(out, r)
		}
	}
	return out
}

// Find returns the row for a path relative to the scratchpad.
func (m Manifest) Find(path string) (Row, bool) {
	for _, r := range m.Files {
		if r.Path == path {
			return r, true
		}
	}
	return Row{}, false
}

// SortNewest orders drafts by file time, newest first.
func SortNewest(ds []Draft) {
	sort.SliceStable(ds, func(i, j int) bool { return ds[i].ModTime().After(ds[j].ModTime()) })
}

// CopyPath is where the store keeps the copy of rel. It refuses a path that
// would leave the session's files folder.
func CopyPath(storeDir, sessionID, rel string) (string, error) {
	dir, err := SessionDir(storeDir, sessionID)
	if err != nil {
		return "", err
	}
	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("scratch: %q is not a path inside the scratchpad", rel)
	}
	return filepath.Join(filesDir(dir), local), nil
}

// filesDir holds the saved copies inside a session's scratch folder.
func filesDir(sessionDir string) string {
	return filepath.Join(sessionDir, "files")
}

// HasCopy reports whether the store holds a copy of the row's file.
func (r Row) HasCopy() bool {
	return r.Saved && r.State != StateExpired
}

// ModTime is the file time of the row, or the zero time when it has none.
func (r Row) ModTime() time.Time {
	t, err := time.Parse(time.RFC3339Nano, r.MTime)
	if err != nil {
		return time.Time{}
	}
	return t
}

// HasItem reports whether item was active when the draft changed.
func (r Row) HasItem(item string) bool {
	for _, it := range r.WorkItems {
		if it == item {
			return true
		}
	}
	return false
}
