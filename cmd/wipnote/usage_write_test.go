package main

import (
	"errors"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/limits"
)

var errUsageSink = errors.New("sink is closed")

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errUsageSink }

// A report that cannot be written must fail the command, with or without meters.
func TestUsageReturnsWriteErrors(t *testing.T) {
	usageProject(t)
	check := func(name string) {
		t.Helper()
		for _, format := range []string{"text", "json"} {
			if err := printUsage(brokenWriter{}, format); !errors.Is(err, errUsageSink) {
				t.Errorf("%s %s: err %v", name, format, err)
			}
		}
	}
	check("no meters")
	err := limits.DefaultStore().Append(limits.Snapshot{Provider: "claude", Kind: "weekly_all", Percent: 1,
		ResetsAt: time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC), TakenAt: time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC),
		Source: "usage_report", Provenance: "official"})
	if err != nil {
		t.Fatal(err)
	}
	check("one meter")
}

// A missing projection can mean a reset comes first or the estimate has passed,
// so the line claims neither.
func TestUsageLineWithoutProjection(t *testing.T) {
	burn := 2.0
	reset := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	got := meterLine(limits.Meter{Provider: "claude", Kind: "weekly_all", Percent: 100, ResetsAt: reset,
		Provenance: "official", BurnPerHour: &burn})
	want := "claude weekly_all: 100% (official), resets 2026-12-12 06:00Z (official), burn 2.00%/h (estimate), no exhaustion projected (estimate)"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
