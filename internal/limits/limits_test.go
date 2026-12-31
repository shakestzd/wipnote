package limits

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

var (
	reset = at("2026-12-12T06:00:00Z")
	taken = at("2026-12-07T13:59:00Z")
)

func snap(kind, scope string, pct float64, takenAt, resets time.Time) Snapshot {
	return Snapshot{Provider: "claude", Kind: kind, Scope: scope, Percent: pct, ResetsAt: resets,
		TakenAt: takenAt, Source: SourceUsageReport, Provenance: ProvenanceOfficial}
}

func TestParseUsageReportFromRealLog(t *testing.T) {
	f, err := os.Open("testdata/usage_report.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := ParseUsageReport(f, taken)
	if err != nil {
		t.Fatal(err)
	}
	want := []Snapshot{snap("weekly_all", "", 23, taken, reset), snap("weekly_scoped", "Fable", 44, taken, reset)}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("snapshot %d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

// Claude Code names the 5-hour meter "session"; spend limits keep their name.
func TestParseUsageReportMapsKinds(t *testing.T) {
	line := `{"usage_report":{"rate_limits":{"limits":[` +
		`{"kind":"session","percent":7,"resets_at":"2026-12-07T18:00:00+00:00"},` +
		`{"kind":"spend_limit","percent":12,"resets_at":"2027-01-01T00:00:00+00:00"},` +
		`{"kind":"brand_new","percent":1,"resets_at":"2027-01-01T00:00:00+00:00"},` +
		`{"kind":"weekly_all","percent":3,"resets_at":null}]}}}`
	got, err := ParseUsageReport(strings.NewReader(line), taken)
	if err != nil || len(got) != 2 || got[0].Kind != "five_hour" || got[1].Kind != "spend_limit" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestParseUsageReportWithoutLimitsFails(t *testing.T) {
	for _, log := range []string{"", "not json\n", `{"usage_report":{"rate_limits":{"limits":[]}}}`} {
		if _, err := ParseUsageReport(strings.NewReader(log), taken); err == nil || !strings.Contains(err.Error(), "no limits") {
			t.Errorf("log %q: err %v", log, err)
		}
	}
}

func TestFromStatusLine(t *testing.T) {
	// 1797055200 is 2026-12-12T06:00:00Z; only the seven_day window is present.
	in := `{"session_id":"s1","model":{"id":"claude-sonnet-5-5"},"rate_limits":{"seven_day":{"used_percentage":23.5,"resets_at":1797055200}}}`
	got := FromStatusLine([]byte(in), taken)
	want := snap("weekly_all", "", 23.5, taken, at("2026-12-12T06:00:00Z"))
	want.Source, want.SessionID, want.Model = SourceStatusLine, "s1", "claude-sonnet-5-5"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	both := `{"rate_limits":{"five_hour":{"used_percentage":1,"resets_at":1797055200},"seven_day":{"used_percentage":2,"resets_at":1797055200}}}`
	if got := FromStatusLine([]byte(both), taken); len(got) != 2 || got[0].Kind != "five_hour" {
		t.Fatalf("both windows: %+v", got)
	}
	for _, none := range []string{`{}`, `{"rate_limits":{}}`, `{"rate_limits":{"five_hour":{"used_percentage":1}}}`, `x`} {
		if got := FromStatusLine([]byte(none), taken); len(got) != 0 {
			t.Errorf("%s: %+v", none, got)
		}
	}
}

func TestStoreRoundTripAppends(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "usage"))
	if got, err := s.History(); err != nil || len(got) != 0 {
		t.Fatalf("empty: %+v %v", got, err)
	}
	a, b := snap("weekly_all", "", 1, taken, reset), snap("weekly_scoped", "Fable", 2, taken, reset)
	if err := s.Append(a); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(b); err != nil {
		t.Fatal(err)
	}
	got, err := s.History()
	if err != nil || len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("got %+v err %v", got, err)
	}
}

// A torn line must not hide the rest of the history.
func TestStoreSkipsBadLines(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := os.WriteFile(filepath.Join(s.Dir, historyFile), []byte("{\"kind\":\n{\"percent\":"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(snap("weekly_all", "", 1, taken, reset)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.History(); err != nil || len(got) != 1 {
		t.Fatalf("got %+v err %v", got, err)
	}
}

// The status line refreshes every few seconds: an unchanged reading is kept
// once per ten minutes, a changed one at once.
func TestAppendChangedThrottlesRepeats(t *testing.T) {
	s := NewStore(t.TempDir())
	for _, step := range []struct {
		pct   float64
		after time.Duration
		want  int
	}{{1, 0, 1}, {1, time.Minute, 1}, {2, 2 * time.Minute, 2}, {2, 13 * time.Minute, 3}} {
		if err := s.AppendChanged(snap("weekly_all", "", step.pct, taken.Add(step.after), reset)); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.History(); len(got) != step.want {
			t.Fatalf("after %v: %d snapshots, want %d", step.after, len(got), step.want)
		}
	}
}

func TestDefaultStoreIsInAppHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := DefaultStore().Dir, filepath.Join(home, ".wipnote", "usage"); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestProjection(t *testing.T) {
	now := at("2026-12-07T14:00:00Z")
	hoursAgo := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	for _, tc := range []struct {
		name  string
		snaps []Snapshot
		burn  float64 // -1 means null
		end   string  // "" means null
	}{
		{"one snapshot", []Snapshot{snap("weekly_all", "", 50, now, reset)}, -1, ""},
		// 40 points in 10 h is 4 per hour; 40 left takes 10 h.
		{"exhausts", []Snapshot{snap("weekly_all", "", 20, hoursAgo(10), reset), snap("weekly_all", "", 35, hoursAgo(5), reset), snap("weekly_all", "", 60, now, reset)}, 4, "2026-12-08T00:00:00Z"},
		{"after reset", []Snapshot{snap("weekly_all", "", 10, hoursAgo(10), reset), snap("weekly_all", "", 11, now, reset)}, 0.1, ""},
		{"flat", []Snapshot{snap("weekly_all", "", 10, hoursAgo(10), reset), snap("weekly_all", "", 10, now, reset)}, 0, ""},
		{"old window ignored", []Snapshot{snap("weekly_all", "", 90, hoursAgo(200), hoursAgo(100)), snap("weekly_all", "", 5, now, reset)}, -1, ""},
		{"same instant", []Snapshot{snap("weekly_all", "", 5, now, reset), snap("weekly_all", "", 6, now, reset)}, -1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := BuildReport(tc.snaps, now).Meters
			if len(m) != 1 {
				t.Fatalf("meters %+v", m)
			}
			if got := m[0].BurnPerHour; (got == nil) != (tc.burn < 0) || got != nil && *got != tc.burn {
				t.Errorf("burn %v want %v", got, tc.burn)
			}
			got := ""
			if p := m[0].ProjectedExhaustion; p != nil {
				got = p.Format(time.RFC3339)
			}
			if got != tc.end {
				t.Errorf("exhaustion %q want %q", got, tc.end)
			}
		})
	}
}

func TestReportContractJSON(t *testing.T) {
	first := taken.Add(-50 * time.Hour)
	snaps := []Snapshot{
		// 56 points left must last 71h01m for 13:00 on the 10th.
		snap("weekly_scoped", "Fable", 44-56.0*3000/4261, first, reset),
		snap("weekly_all", "", 2.5, first, reset),
		snap("weekly_scoped", "Fable", 44, taken, reset),
		snap("weekly_all", "", 23, taken, reset),
	}
	const contract = `{"schema":1,"generated_at":"2026-12-07T14:00:00Z","meters":[
	{"provider":"claude","kind":"weekly_all","scope":"","percent":23,"resets_at":"2026-12-12T06:00:00Z","taken_at":"2026-12-07T13:59:00Z","source":"usage_report","provenance":"official","burn_per_hour":0.41,"projected_exhaustion":null},
	{"provider":"claude","kind":"weekly_scoped","scope":"Fable","percent":44,"resets_at":"2026-12-12T06:00:00Z","taken_at":"2026-12-07T13:59:00Z","source":"usage_report","provenance":"official","burn_per_hour":0.79,"projected_exhaustion":"2026-12-10T13:00:00Z"}]}`
	var want bytes.Buffer
	if err := json.Compact(&want, []byte(contract)); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(BuildReport(snaps, at("2026-12-07T14:00:00Z")))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want.String() {
		t.Fatalf("got  %s\nwant %s", got, want.String())
	}
}

func TestReportWithNoMeters(t *testing.T) {
	got, err := json.Marshal(BuildReport([]Snapshot{snap("weekly_all", "", 9, taken, taken)}, reset))
	if err != nil || !strings.Contains(string(got), `"meters":[]`) {
		t.Fatalf("got %s err %v", got, err)
	}
}

func TestConcurrentLimitWriters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "limits.jsonl")
	if err := os.WriteFile(path, []byte(`{"percent":`), 0600); err != nil {
		t.Fatal(err)
	}
	const workers = 48
	start := make(chan struct{})
	done := make(chan error, workers*2)
	for i := range workers {
		go func() {
			<-start
			done <- NewStore(dir).AppendChanged(snap("weekly_all", "", 23, taken, reset))
		}()
		go func() {
			<-start
			done <- NewStore(dir).Append(snap("five_hour", "", float64(i), taken, reset))
		}()
	}
	close(start)
	for range workers * 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if string(lines[0]) != `{"percent":` {
		t.Fatalf("torn line joined next reading: %q", lines[0])
	}
	counts := map[float64]int{}
	weekly := 0
	for _, line := range lines[1:] {
		var reading Snapshot
		if err := json.Unmarshal(line, &reading); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		if reading.Kind == "weekly_all" {
			weekly++
		} else {
			counts[reading.Percent]++
		}
	}
	if weekly != 1 || len(counts) != workers || len(lines) != workers+2 {
		t.Errorf("weekly=%d distinct hourly=%d total lines=%d, want 1, 48, 50", weekly, len(counts), len(lines))
	}
}

func TestEmptyAppendChangedDoesNoIO(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "limits.jsonl"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := NewStore(dir).AppendChanged(); err != nil {
		t.Errorf("empty append read history: %v", err)
	}
	missing := filepath.Join(dir, "missing")
	if err := NewStore(missing).AppendChanged(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("empty append created a directory: %v", err)
	}
}

func TestFlatMeterUsesLatestSource(t *testing.T) {
	first := snap("weekly_all", "", 30, taken, reset)
	last := snap("weekly_all", "", 30, taken.Add(time.Hour), reset)
	last.Source, last.Provenance = "status_line", "estimate"
	m := onlyMeter(t, last.TakenAt, first, last)
	if m.Source != "status_line" || m.Provenance != "estimate" || !m.TakenAt.Equal(last.TakenAt) {
		t.Fatalf("latest reading metadata mismatch: %+v", m)
	}
}

func TestIndependentStatusWindows(t *testing.T) {
	for _, tc := range []struct{ name, windows, kind string }{
		{"bad short", `"five_hour":false,"seven_day":{"used_percentage":23,"resets_at":1797055200}`, "weekly_all"},
		{"bad weekly", `"seven_day":{"used_percentage":"?"},"five_hour":{"used_percentage":23,"resets_at":1797055200}`, "five_hour"},
		{"fraction", `"seven_day":{"used_percentage":23,"resets_at":1797055200.75}`, "weekly_all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := FromStatusLine([]byte(`{"rate_limits":{`+tc.windows+`}}`), taken)
			if len(got) != 1 || got[0].Kind != tc.kind || got[0].Percent != 23 || !got[0].ResetsAt.Equal(reset) {
				t.Fatalf("want one %s reading at 23%% resetting at 06:00Z, got %+v", tc.kind, got)
			}
		})
	}
}

func TestLimitWritesRequireLock(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := os.Mkdir(filepath.Join(s.Dir, "limits.jsonl.lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, write := range []func(...Snapshot) error{s.Append, s.AppendChanged} {
		if err := write(snap("weekly_all", "", 23, taken, reset)); err == nil {
			t.Error("write succeeded without a lock")
		}
	}
}
