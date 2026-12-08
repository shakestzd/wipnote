package limits

import (
	"encoding/json"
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

// A stale reading from an idle session must not lower the meter. The percent is
// the window's highest; taken_at is when the window was last read.
func TestMeterNeverFallsWithinAWindow(t *testing.T) {
	now := at("2026-12-07T14:00:00Z")
	t10, t12 := at("2026-12-07T10:00:00Z"), at("2026-12-07T12:00:00Z")
	t13 := at("2026-12-07T13:00:00Z")
	m := onlyMeter(t, now,
		snap("weekly_all", "", 20, at("2026-12-07T08:00:00Z"), reset),
		snap("weekly_all", "", 30, t10, reset),
		snap("weekly_all", "", 30, t12, reset),
		snap("weekly_all", "", 25, t13, reset))
	if m.Percent != 30 || !m.TakenAt.Equal(t13) {
		t.Fatalf("got %v%% at %v, want 30%% at %v", m.Percent, m.TakenAt, t13)
	}
	// 10 points from the reading at 08:00 to the one at 13:00.
	if m.BurnPerHour == nil || *m.BurnPerHour != 2 {
		t.Fatalf("burn %v want 2", m.BurnPerHour)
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

// The band reads taken_at as "last checked": a flat meter refreshed now says so.
func TestContractFlatMeterReportsLastCheck(t *testing.T) {
	now := at("2026-12-07T14:00:00Z")
	got, err := json.Marshal(BuildReport([]Snapshot{
		snap("weekly_all", "", 20, at("2026-12-07T00:00:00Z"), reset),
		snap("weekly_all", "", 30, at("2026-12-07T00:05:00Z"), reset),
		snap("weekly_all", "", 30, now, reset),
	}, now))
	if err != nil {
		t.Fatal(err)
	}
	// 10 points over the 14 hours read is 0.71 an hour; the 70 left take 98 hours.
	const want = `{"schema":1,"generated_at":"2026-12-07T14:00:00Z","meters":[{"provider":"claude","kind":"weekly_all","scope":"","percent":30,` +
		`"resets_at":"2026-12-12T06:00:00Z","taken_at":"2026-12-07T14:00:00Z","source":"usage_report","provenance":"official",` +
		`"burn_per_hour":0.71,"projected_exhaustion":"2026-12-11T16:00:00Z"}]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// A projection already in the past says nothing.
func TestNoExhaustionBeforeGeneratedAt(t *testing.T) {
	first := snap("weekly_all", "", 50, at("2026-12-07T10:00:00Z"), reset)
	last := snap("weekly_all", "", 90, at("2026-12-07T12:00:00Z"), reset)
	// 20 an hour; the last 10 points run out at 12:30.
	before := onlyMeter(t, at("2026-12-07T12:30:00Z"), first, last)
	if p := before.ProjectedExhaustion; p == nil || !p.Equal(at("2026-12-07T12:30:00Z")) {
		t.Fatalf("at generated_at: %v", p)
	}
	after := onlyMeter(t, at("2026-12-07T12:30:01Z"), first, last)
	if after.ProjectedExhaustion != nil || after.BurnPerHour == nil || *after.BurnPerHour != 20 {
		t.Fatalf("past: burn %v end %v", after.BurnPerHour, after.ProjectedExhaustion)
	}
}
