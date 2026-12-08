package limits

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

const (
	// stampFile's mtime is the last time a probe was started.
	stampFile             = "refresh.stamp"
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

// Fresh reports a usage report younger than age.
func (s *Store) Fresh(now time.Time, age time.Duration) (bool, error) {
	history, err := s.History()
	if err != nil {
		return false, err
	}
	var reports []Snapshot
	for _, snap := range history {
		if snap.Source == SourceUsageReport {
			reports = append(reports, snap)
		}
	}
	return len(reports) > 0 && now.Sub(newest(reports)) < age, nil
}

// MarkAttempt records that a probe starts now, so a failed one backs off.
func (s *Store) MarkAttempt(now time.Time) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, stampFile)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return err
	}
	return os.Chtimes(path, now, now)
}

// attemptedWithin reports a probe started less than age ago.
func (s *Store) attemptedWithin(now time.Time, age time.Duration) bool {
	info, err := os.Stat(filepath.Join(s.Dir, stampFile))
	return err == nil && now.Sub(info.ModTime()) < age
}

// Trigger starts a background refresh when one is due.
type Trigger struct {
	Store    *Store
	Interval time.Duration // 0 is off
	Now      func() time.Time
	Start    func() error // starts the refresh without waiting for it
}

// Run starts at most one refresh per interval, and none while a probe runs or
// the latest usage report is younger than the interval.
func (t *Trigger) Run() (started bool, err error) {
	now := t.Now()
	if t.Interval <= 0 || t.Store.attemptedWithin(now, t.Interval) || t.Store.probeLocked(now) {
		return false, nil
	}
	fresh, err := t.Store.Fresh(now, t.Interval)
	if err != nil || fresh {
		return false, err
	}
	// Stamp first: a start that fails must wait an interval too.
	if err := t.Store.MarkAttempt(now); err != nil {
		return false, err
	}
	if err := t.Start(); err != nil {
		return false, err
	}
	return true, nil
}
