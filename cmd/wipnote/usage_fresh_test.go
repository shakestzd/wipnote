package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// freshFixture is a store and a transcript folder in which sessions sessions
// reached the threshold before now: every second one stayed held, the others
// went on in a fresh session.
type freshFixture struct {
	t           *testing.T
	store, root string
}

func (f freshFixture) write(path string, lines ...any) {
	f.t.Helper()
	var b strings.Builder
	for _, l := range lines {
		if s, ok := l.(string); ok {
			b.WriteString(s + "\n")
			continue
		}
		data, err := json.Marshal(l)
		if err != nil {
			f.t.Fatal(err)
		}
		b.WriteString(string(data) + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// call is a transcript line of one API call that reads file.
func (freshFixture) call(id string, at time.Time, tokens int, file string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"content":[{"type":"tool_use","id":"t-%s","name":"Read","input":{"file_path":%q}}],"usage":{"input_tokens":%d}}}`,
		at.Format(time.RFC3339), id, id, file, tokens)
}

func (f freshFixture) fill(sessions int, now time.Time) {
	before, after := usage.SwitchDefaultAt.Add(-24*time.Hour), usage.SwitchDefaultAt.Add(24*time.Hour)
	var events, handoffs []any
	for i := range sessions {
		old, fresh := fmt.Sprintf("old%d", i), fmt.Sprintf("fresh%d", i)
		e := usage.ThresholdRecord{Event: usage.EventID(old, 250_000, 1), Time: after, Session: old, Threshold: 250_000, Ordinal: 1, Root: true, Outcome: usage.OutcomeReached}
		h := usage.HandoffRecord{Event: e.Event, Session: old, Time: after.Add(time.Minute), Path: "/h.md"}
		events = append(events, e, e.With(usage.OutcomeHeld, "the prompt waits for the switch", after.Add(2*time.Minute)))
		handoffs = append(handoffs, h)
		f.write(filepath.Join(f.root, "-p", old+".jsonl"), f.call("o", before, 250_000, "/repo/a.go"))
		if i%2 == 0 {
			h.Time, h.Consumed = after.Add(3*time.Minute), fresh
			handoffs = append(handoffs, h)
			f.write(filepath.Join(f.root, "-p", fresh+".jsonl"), f.call("f1", after.Add(4*time.Minute), 61_000, "/repo/a.go"), f.call("f2", after.Add(5*time.Minute), 1_000, "/repo/new.go"))
		}
	}
	f.write(usage.ThresholdsPath(f.store), events...)
	f.write(usage.HandoffsPath(f.store), handoffs...)
}

func freshReport(t *testing.T, sessions int, now time.Time, args ...string) (string, freshFixture) {
	t.Helper()
	dir, _ := usageProject(t)
	usageNow = func() time.Time { return now }
	f := freshFixture{t: t, store: filepath.Join(dir, ".wipnote"), root: t.TempDir()}
	f.fill(sessions, now)
	out, err := executeUsageCmd(append([]string{"--transcripts", f.root}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out, f
}

func TestUsageFreshStartReport(t *testing.T) {
	out, _ := freshReport(t, 20, usage.SwitchDefaultAt.Add(8*24*time.Hour))
	want := `Fresh start at the context threshold, last 30 days
  Threshold events by outcome: 20 (taken 10, held 10)
  Pick-up rate of ready handoffs: 50% (10 of 20, root sessions)
  Units per call, 7 days before and after 2027-01-01: 250k before (20 calls), 31k after (20 calls), change -88%
  First-call cost of fresh sessions, median: 61k units (10 sessions)
  Reads in the first 20 calls of a fresh session: median 2, total 20 in 10 sessions, 10 of 20 repeat a file that the source session read
`
	if !strings.Contains(out, want) {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestUsageFreshStartReport_BelowTheMinimumAndNotDue(t *testing.T) {
	out, _ := freshReport(t, 4, usage.SwitchDefaultAt.Add(2*24*time.Hour))
	for _, want := range []string{
		"Pick-up rate of ready handoffs: not shown, 4 ready is below the minimum of 10\n",
		"31k after (4 calls), the check is due on 2027-01-08\n",
		"median: 61k units (2 sessions, below the minimum of 10: notices use the configured value)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestUsageFreshStartReport_ShortLookBack(t *testing.T) {
	out, _ := freshReport(t, 4, usage.SwitchDefaultAt.Add(8*24*time.Hour), "--days", "9")
	if want := "not shown, --days does not reach back to 2026-12-25\n"; !strings.Contains(out, want) {
		t.Errorf("missing %q in\n%s", want, out)
	}
}

func TestUsageReportNamesUnreadableRecords(t *testing.T) {
	now := usage.SwitchDefaultAt.Add(8 * 24 * time.Hour)
	_, f := freshReport(t, 2, now)
	torn := filepath.Join(f.root, "-p", "torn.jsonl")
	f.write(torn, `{"type":"assis`)
	f.write(usage.HandoffsPath(f.store), "{")
	out, err := executeUsageCmd("--transcripts", f.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{torn, usage.HandoffsPath(f.store)} {
		if !strings.Contains(out, "  "+path+": 1 line(s), the first is line 1: ") {
			t.Errorf("%s is not named in\n%s", path, out)
		}
	}
	js, err := executeUsageCmd("--transcripts", f.root, "--json")
	var rep usage.Report
	if err != nil || json.Unmarshal([]byte(js), &rep) != nil || len(rep.Unreadable) != 2 || rep.FreshStart == nil {
		t.Errorf("json: %v %s", err, js)
	}
}
