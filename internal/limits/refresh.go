package limits

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

const (
	// stampFile's mtime is what the hook reads: when it last started a child,
	// or the time a skipping child moved it back to.
	stampFile = "refresh.stamp"
	// attemptFile's mtime is the last probe attempt, set under the probe lock.
	attemptFile           = "refresh.attempt"
	defaultRefreshMinutes = 15
)

// RefreshInterval is usage.refreshMinutes from the layered wipnote config,
// user < project < local. 0 turns the automatic refresh off; a missing or bad
// value keeps the default.
func RefreshInterval(projectDir string) time.Duration {
	var raw struct {
		RefreshMinutes json.RawMessage `json:"refreshMinutes"`
	}
	paths.ReadLayeredConfig(projectDir, paths.LayeredOptions{Section: "usage"}, &raw)
	// Decoded apart: a failed decode into an int field would read as 0, off.
	minutes := defaultRefreshMinutes
	if err := json.Unmarshal(raw.RefreshMinutes, &minutes); err != nil || minutes < 0 {
		minutes = defaultRefreshMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// ClaimAttempt decides whether an automatic probe is due, and records the
// attempt when it is. The caller holds the probe lock. None is due while the
// last attempt or the latest usage report is younger than age.
func (s *Store) ClaimAttempt(now time.Time, age time.Duration) (bool, error) {
	last, tried := s.mtime(attemptFile)
	if !tried || now.Sub(last) >= age {
		report, err := s.lastReport()
		if err != nil {
			return false, err
		}
		if report.IsZero() || now.Sub(report) >= age {
			return true, s.touch(attemptFile, now)
		}
		last = report
	}
	// Move the hook's stamp back, so it starts a child again once last ages out.
	return false, s.touch(stampFile, last)
}

// lastReport is when the latest usage report was taken, zero when none was.
func (s *Store) lastReport() (time.Time, error) {
	history, err := s.History()
	if err != nil {
		return time.Time{}, err
	}
	var reports []Snapshot
	for _, snap := range history {
		if snap.Source == SourceUsageReport {
			reports = append(reports, snap)
		}
	}
	return newest(reports), nil
}

// touch sets the mtime of the named empty file, creating it.
func (s *Store) touch(name string, at time.Time) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, name)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return err
	}
	return os.Chtimes(path, at, at)
}

func (s *Store) mtime(name string) (time.Time, bool) {
	info, err := os.Stat(filepath.Join(s.Dir, name))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

// Trigger starts a background refresh when one is due.
type Trigger struct {
	Store    *Store
	Interval time.Duration // 0 is off
	Now      func() time.Time
	Start    func() error // starts the refresh without waiting for it
}

// Run starts at most one child per interval. It costs one stat when none is
// due: snapshot age and the probe lock are the child's checks.
func (t *Trigger) Run() (started bool, err error) {
	now := t.Now()
	if t.Interval <= 0 {
		return false, nil
	}
	if at, ok := t.Store.mtime(stampFile); ok && now.Sub(at) < t.Interval {
		return false, nil
	}
	// Stamp first: a start that fails must wait an interval too.
	if err := t.Store.touch(stampFile, now); err != nil {
		return false, err
	}
	if err := t.Start(); err != nil {
		return false, err
	}
	return true, nil
}
