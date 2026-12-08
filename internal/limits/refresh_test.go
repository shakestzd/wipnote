package limits

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var refreshNow = time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)

func reading(source string, taken, resets time.Time) Snapshot {
	return Snapshot{Provider: "claude", Kind: "weekly_all", Percent: 23, ResetsAt: resets,
		TakenAt: taken, Source: source, Provenance: "official"}
}

// triggerOn is a trigger over a store holding one usage report of the given
// age, counting the processes it starts.
func triggerOn(t *testing.T, age time.Duration) (*Trigger, *int) {
	t.Helper()
	s := NewStore(t.TempDir())
	if err := s.Append(reading(SourceUsageReport, refreshNow.Add(-age), refreshNow.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	starts := 0
	return &Trigger{Store: s, Interval: 15 * time.Minute, Now: func() time.Time { return refreshNow },
		Start: func() error { starts++; return nil }}, &starts
}

func run(t *testing.T, tr *Trigger) {
	t.Helper()
	if _, err := tr.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestStaleSnapshotStartsExactlyOneRefresh(t *testing.T) {
	tr, starts := triggerOn(t, 16*time.Minute)
	run(t, tr)
	run(t, tr)
	if *starts != 1 {
		t.Fatalf("starts %d, want 1", *starts)
	}
}

func TestEmptyStoreStartsARefresh(t *testing.T) {
	starts := 0
	tr := &Trigger{Store: NewStore(filepath.Join(t.TempDir(), "usage")), Interval: 15 * time.Minute,
		Now: func() time.Time { return refreshNow }, Start: func() error { starts++; return nil }}
	run(t, tr)
	if starts != 1 {
		t.Fatalf("starts %d, want 1", starts)
	}
}

func TestFreshSnapshotStartsNone(t *testing.T) {
	tr, starts := triggerOn(t, 14*time.Minute)
	run(t, tr)
	if *starts != 0 {
		t.Fatalf("starts %d, want 0", *starts)
	}
}

func TestOnlyUsageReportsCountAsFresh(t *testing.T) {
	tr, starts := triggerOn(t, time.Hour)
	if err := tr.Store.Append(reading(SourceStatusLine, refreshNow, refreshNow.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	run(t, tr)
	if *starts != 1 {
		t.Fatalf("starts %d, want 1", *starts)
	}
}

func TestHeldLockStartsNone(t *testing.T) {
	tr, starts := triggerOn(t, time.Hour)
	unlock, ok, err := tr.Store.TryProbeLock(refreshNow.Add(-4 * time.Minute))
	if err != nil || !ok {
		t.Fatalf("lock ok %v err %v", ok, err)
	}
	defer unlock()
	run(t, tr)
	if *starts != 0 {
		t.Fatalf("starts %d, want 0", *starts)
	}
}

func TestZeroIntervalStartsNone(t *testing.T) {
	tr, starts := triggerOn(t, time.Hour)
	tr.Interval = 0
	run(t, tr)
	if *starts != 0 {
		t.Fatalf("starts %d, want 0", *starts)
	}
}

func TestFailedProbeBacksOffOneInterval(t *testing.T) {
	tr, _ := triggerOn(t, time.Hour)
	now, starts := refreshNow, 0
	tr.Now = func() time.Time { return now }
	tr.Start = func() error { starts++; return errors.New("no claude") }
	if _, err := tr.Run(); err == nil {
		t.Fatal("start error lost")
	}
	now = refreshNow.Add(14 * time.Minute)
	run(t, tr)
	if starts != 1 {
		t.Fatalf("starts %d inside the interval, want 1", starts)
	}
	now = refreshNow.Add(16 * time.Minute)
	_, _ = tr.Run()
	if starts != 2 {
		t.Fatalf("starts %d after the interval, want 2", starts)
	}
}

func TestProbeLockHeldThenStale(t *testing.T) {
	s := NewStore(t.TempDir())
	first, ok, err := s.TryProbeLock(refreshNow)
	if err != nil || !ok {
		t.Fatalf("first ok %v err %v", ok, err)
	}
	if _, ok, _ := s.TryProbeLock(refreshNow.Add(4 * time.Minute)); ok {
		t.Fatal("held lock taken")
	}
	_, ok, _ = s.TryProbeLock(refreshNow.Add(6 * time.Minute))
	if !ok {
		t.Fatal("stale lock not taken")
	}
	first() // the dead holder must not free its successor's lock
	if _, ok, _ := s.TryProbeLock(refreshNow.Add(7 * time.Minute)); ok {
		t.Fatal("old holder released the new lock")
	}
}

func TestProbeLockReleases(t *testing.T) {
	s := NewStore(t.TempDir())
	unlock, _, _ := s.TryProbeLock(refreshNow)
	unlock()
	if _, ok, _ := s.TryProbeLock(refreshNow); !ok {
		t.Fatal("released lock still held")
	}
}

func TestConcurrentAppendChangedWritesOneRow(t *testing.T) {
	for range 10 {
		dir := t.TempDir()
		snap := reading(SourceStatusLine, refreshNow, refreshNow.Add(time.Hour))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				<-start
				if err := NewStore(dir).AppendChanged(snap); err != nil {
					t.Error(err)
				}
			})
		}
		close(start)
		wg.Wait()
		if got, err := NewStore(dir).History(); err != nil || len(got) != 1 {
			t.Fatalf("rows %d err %v, want 1", len(got), err)
		}
	}
}

func TestAppendPrunesWindowsResetOver14DaysAgo(t *testing.T) {
	s := NewStore(t.TempDir())
	day := 24 * time.Hour
	taken := refreshNow.Add(-20 * day)
	seed := []Snapshot{
		reading(SourceUsageReport, taken, refreshNow.Add(-15*day)),
		reading(SourceUsageReport, taken, refreshNow.Add(-13*day)),
		reading(SourceUsageReport, taken, refreshNow.Add(2*day)),
	}
	if err := s.Append(seed...); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(reading(SourceUsageReport, refreshNow, refreshNow.Add(day))); err != nil {
		t.Fatal(err)
	}
	got, err := s.History()
	if err != nil {
		t.Fatal(err)
	}
	var resets []time.Duration
	for _, g := range got {
		resets = append(resets, g.ResetsAt.Sub(refreshNow))
	}
	if len(resets) != 3 || resets[0] != -13*day || resets[1] != 2*day || resets[2] != day {
		t.Fatalf("kept %v", resets)
	}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") || strings.HasSuffix(e.Name(), ".lock") {
			t.Errorf("left behind %s", e.Name())
		}
	}
}

func TestRefreshInterval(t *testing.T) {
	cases := map[string]time.Duration{
		"":                                    15 * time.Minute,
		`{"usage":{"refreshMinutes":0}}`:      0,
		`{"usage":{"refreshMinutes":5}}`:      5 * time.Minute,
		`{"usage":{"refreshMinutes":-1}}`:     15 * time.Minute,
		`{"usage":{"refreshMinutes":"soon"}}`: 15 * time.Minute,
	}
	for body, want := range cases {
		t.Setenv("HOME", t.TempDir())
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, ".wipnote"), 0o755); err != nil {
			t.Fatal(err)
		}
		if body != "" {
			if err := os.WriteFile(filepath.Join(project, ".wipnote", "config.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := RefreshInterval(project); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
	}
}
