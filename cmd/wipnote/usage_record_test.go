package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/limits"
)

const validUsageRecord = `[{"kind":"five_hour","percentUsed":0,"resetsAt":"2026-12-01T03:00:00Z"},{"kind":"seven_day","percentUsed":100,"resetsAt":"2026-12-06T01:00:00+01:00"}]`

// usageRecordFixture gives an empty home, an empty project and a run of
// `usage record` on the given input.
func usageRecordFixture(t *testing.T) (home, dir string, run func(string) error) {
	t.Helper()
	home, dir = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "example")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Chdir(dir)
	old := usageNow
	t.Cleanup(func() { usageNow = old })
	usageNow = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	return home, dir, func(input string) error {
		root := buildRootFor([]string{"usage", "record"})
		root.SetIn(strings.NewReader(input))
		return root.Execute()
	}
}

func TestUsageRecordRejectsInvalidInput(t *testing.T) {
	home, _, run := usageRecordFixture(t)
	const valid = validUsageRecord
	cmd, _, err := buildRoot().Find([]string{"usage", "record"})
	if err != nil || cmd.Name() != "record" || !cmd.Hidden {
		t.Errorf("missing hidden usage record")
	}
	for _, bad := range []string{
		"[", valid + "[]", strings.Repeat(" ", 16385) + valid,
		`[{"kind":"other","percentUsed":24,"resetsAt":"2026-12-06T00:00:00Z"}]`,
		`[{"kind":"seven_day","percentUsed":101,"resetsAt":"2026-12-06T00:00:00Z"}]`,
		`[{"kind":"five_hour","percentUsed":-1,"resetsAt":"2026-12-06T00:00:00Z"}]`,
		`[{"kind":"five_hour","resetsAt":"2026-12-06T00:00:00Z"}]`,
		`[{"kind":"seven_day","percentUsed":55,"resetsAt":"bad"}]`,
		`[{"kind":"seven_day","percentUsed":55}]`,
	} {
		if run(bad) == nil {
			t.Errorf("accepted invalid input of length %d", len(bad))
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".wipnote")); !os.IsNotExist(err) {
		t.Errorf("invalid input created app data")
	}
}

func TestUsageRecordStoresKnownLimits(t *testing.T) {
	home, dir, run := usageRecordFixture(t)
	for range 2 {
		if err := run(strings.Replace(validUsageRecord, "[", `[{"kind":"unknown","percentUsed":50},`, 1)); err != nil {
			t.Fatalf("record: %v", err)
		}
	}
	h, err := limits.DefaultStore().History()
	if err != nil || len(h) != 2 || h[0].Kind != "five_hour" || h[0].Percent != 0 ||
		h[1].Kind != "weekly_all" || h[1].Percent != 100 || h[1].Provider != "claude" ||
		h[1].ResetsAt.Format(time.RFC3339) != "2026-12-06T00:00:00Z" ||
		h[1].TakenAt.Format(time.RFC3339) != "2026-12-01T00:00:00Z" {
		t.Fatalf("unexpected history %v, %v", h, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("project changes: %v %v", entries, err)
	}
	if entries, err := os.ReadDir(filepath.Join(home, ".wipnote")); err != nil || len(entries) != 1 || entries[0].Name() != "usage" {
		t.Errorf("unexpected app data: %v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(home, "data")); !os.IsNotExist(err) {
		t.Error("registered project")
	}
}
