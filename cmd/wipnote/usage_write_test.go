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
