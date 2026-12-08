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

// Point 4: the hook looks at its stamp only. An unreadable history, a fresh
// report and a held lock are all left to the child.
func TestHookTriggerReadsOnlyTheStamp(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "limits.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	starts := 0
	tr := &Trigger{Store: NewStore(dir), Interval: 15 * time.Minute,
		Now: func() time.Time { return refreshNow }, Start: func() error { starts++; return nil }}
	run(t, tr)
	if starts != 1 {
		t.Fatalf("starts %d, want 1", starts)
	}
}

func claim(t *testing.T, s *Store, at time.Time) bool {
	t.Helper()
	due, err := s.ClaimAttempt(at, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return due
}

// Point 3: the interval holds inside the child, under the probe lock.
func TestClaimAttemptAllowsOneAttemptPerInterval(t *testing.T) {
	s := NewStore(t.TempDir())
	if !claim(t, s, refreshNow) {
		t.Fatal("first attempt refused")
	}
	if claim(t, s, refreshNow.Add(14*time.Minute)) {
		t.Fatal("second attempt inside the interval")
	}
	if !claim(t, s, refreshNow.Add(16*time.Minute)) {
		t.Fatal("attempt after the interval refused")
	}
}

func TestClaimAttemptCountsOnlyUsageReports(t *testing.T) {
	tr, _ := triggerOn(t, time.Hour)
	if err := tr.Store.Append(reading(SourceStatusLine, refreshNow, refreshNow.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if !claim(t, tr.Store, refreshNow) {
		t.Fatal("a status line row counted as a usage report")
	}
}

// A skipped child moves the hook stamp back, so the next start comes when the
// report ages out and not a whole interval later.
func TestSkippedAttemptRetriesWhenTheReportAges(t *testing.T) {
	tr, starts := triggerOn(t, 14*time.Minute)
	now := refreshNow
	tr.Now = func() time.Time { return now }
	run(t, tr)
	if claim(t, tr.Store, now) {
		t.Fatal("probed a fresh report")
	}
	now = refreshNow.Add(30 * time.Second)
	run(t, tr)
	if *starts != 1 {
		t.Fatalf("starts %d before the report aged, want 1", *starts)
	}
	now = refreshNow.Add(61 * time.Second)
	run(t, tr)
	if *starts != 2 {
		t.Fatalf("starts %d after the report aged, want 2", *starts)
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
		if strings.Contains(e.Name(), ".tmp") || strings.HasSuffix(e.Name(), ".guard") {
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
