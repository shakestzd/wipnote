package limits

import (
	"strings"
	"testing"
	"time"
)

func onlyMeter(t *testing.T, now time.Time, snaps ...Snapshot) Meter {
	t.Helper()
	m := BuildReport(snaps, now).Meters
	if len(m) != 1 {
		t.Fatalf("meters %+v", m)
	}
	return m[0]
}

// A stale reading from an idle session must not lower the meter. The reported
// reading is the earliest at the highest percent.
func TestMeterNeverFallsWithinAWindow(t *testing.T) {
	now := at("2026-12-07T14:00:00Z")
	t10, t12 := at("2026-12-07T10:00:00Z"), at("2026-12-07T12:00:00Z")
	m := onlyMeter(t, now,
		snap("weekly_all", "", 20, at("2026-12-07T08:00:00Z"), reset),
		snap("weekly_all", "", 30, t10, reset),
		snap("weekly_all", "", 30, t12, reset),
		snap("weekly_all", "", 25, at("2026-12-07T13:00:00Z"), reset))
	if m.Percent != 30 || !m.TakenAt.Equal(t10) {
		t.Fatalf("got %v%% at %v, want 30%% at %v", m.Percent, m.TakenAt, t10)
	}
	// From 20% at 08:00 to 30% at 10:00.
	if m.BurnPerHour == nil || *m.BurnPerHour != 5 {
		t.Fatalf("burn %v want 5", m.BurnPerHour)
	}
}

// The current window is the latest reset still ahead, even when a reading of
// an earlier one was captured later.
func TestCurrentWindowIsTheLatestReset(t *testing.T) {
	now := at("2026-12-07T14:00:00Z")
	earlier := at("2026-12-07T15:00:00Z")
	m := onlyMeter(t, now,
		snap("five_hour", "", 5, at("2026-12-07T13:00:00Z"), reset),
		snap("five_hour", "", 90, at("2026-12-07T13:50:00Z"), earlier))
	if m.Percent != 5 || !m.ResetsAt.Equal(reset) {
		t.Fatalf("got %+v", m)
	}
}

func TestBurnNeedsThirtyMinutes(t *testing.T) {
	now := at("2026-12-07T14:00:00Z")
	first := snap("weekly_all", "", 10, at("2026-12-07T13:00:00Z"), reset)
	short := onlyMeter(t, now, first, snap("weekly_all", "", 20, at("2026-12-07T13:29:59Z"), reset))
	if short.BurnPerHour != nil || short.ProjectedExhaustion != nil {
		t.Fatalf("under 30 minutes: burn %v end %v", short.BurnPerHour, short.ProjectedExhaustion)
	}
	long := onlyMeter(t, now, first, snap("weekly_all", "", 20, at("2026-12-07T13:30:00Z"), reset))
	if long.BurnPerHour == nil || *long.BurnPerHour != 20 {
		t.Fatalf("at 30 minutes: burn %v want 20", long.BurnPerHour)
	}
}

func TestParseUsageReportSkipsOnlyTheBadLimit(t *testing.T) {
	line := `{"usage_report":{"rate_limits":{"limits":[` +
		`{"kind":"session","percent":7,"resets_at":"soon"},` +
		`{"kind":"weekly_scoped","percent":"high","resets_at":"2026-12-12T06:00:00Z"},` +
		`{"kind":"weekly_all","percent":3,"resets_at":"2026-12-12T06:00:00Z"}]}}}`
	got, err := ParseUsageReport(strings.NewReader(line), taken)
	if err != nil || len(got) != 1 || got[0].Kind != "weekly_all" || got[0].Percent != 3 {
		t.Fatalf("got %+v err %v", got, err)
	}
	bad := `{"usage_report":{"rate_limits":{"limits":[{"kind":"weekly_all","percent":3,"resets_at":"soon"}]}}}`
	if _, err := ParseUsageReport(strings.NewReader(bad), taken); err == nil || !strings.Contains(err.Error(), "no limits") {
		t.Fatalf("only bad limits: %v", err)
	}
}
