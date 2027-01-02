package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/usage"
)

// switchedAt is when the store of the fixture recorded its first threshold event.
var switchedAt = time.Date(2027, 1, 1, 23, 37, 47, 0, time.UTC)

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

// transcript is where Claude Code files a session of the store's project.
func (f freshFixture) transcript(session string) string {
	return filepath.Join(f.root, usage.ProjectFolderName(filepath.Dir(f.store)), session+".jsonl")
}

// call is a transcript line of one API call that reads file, in the store's project.
func (f freshFixture) call(id string, at time.Time, tokens int, file string) string {
	return fmt.Sprintf(`{"type":"assistant","cwd":%q,"timestamp":%q,"message":{"id":%q,"content":[{"type":"tool_use","id":"t-%s","name":"Read","input":{"file_path":%q}}],"usage":{"input_tokens":%d}}}`,
		filepath.Dir(f.store), at.Format(time.RFC3339), id, id, file, tokens)
}

func (f freshFixture) fill(sessions int, now time.Time) {
	before, after := switchedAt.Add(-24*time.Hour), switchedAt
	var events, handoffs []any
	for i := range sessions {
		old, fresh := fmt.Sprintf("old%d", i), fmt.Sprintf("fresh%d", i)
		e := usage.ThresholdRecord{Event: usage.EventID(old, 250_000, 1), Time: after, Session: old, Threshold: 250_000, Ordinal: 1, Root: true, Outcome: usage.OutcomeReached}
		h := usage.HandoffRecord{Event: e.Event, Session: old, Time: after.Add(time.Minute), Path: "/h.md"}
		events = append(events, e, e.With(usage.OutcomeHeld, "the prompt waits for the switch", after.Add(2*time.Minute)))
		handoffs = append(handoffs, h)
		f.write(f.transcript(old), f.call("o", before, 250_000, "/repo/a.go"))
		if i%2 == 0 {
			h.Time, h.Consumed = after.Add(3*time.Minute), fresh
			handoffs = append(handoffs, h)
			f.write(f.transcript(fresh), f.call("f1", after.Add(4*time.Minute), 61_000, "/repo/a.go"), f.call("f2", after.Add(5*time.Minute), 1_000, "/repo/new.go"))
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
	out, _ := freshReport(t, 20, switchedAt.Add(8*24*time.Hour))
	want := `Fresh start at the context threshold, last 30 days
  Threshold events by outcome: 20 (taken 10, held 10)
  Pick-up rate of ready handoffs: 50% (10 of 20, root sessions)
  Units per call in this project, 7 days before and after this store's first threshold event (2027-01-01 23:37 UTC): 250k before (20 calls), 31k after (20 calls), change -88%
` + projectNote() + "\n" + rootSessionNote() + `
  First-call cost of fresh sessions, median: 61k units (10 sessions)
  Reads in the first 20 calls of a fresh session: median 2, total 20 in 10 sessions, 10 of 20 repeat a file that the source session read
`
	if !strings.Contains(out, want) {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestUsageFreshStartReport_BelowTheMinimumAndNotDue(t *testing.T) {
	out, _ := freshReport(t, 4, switchedAt.Add(2*24*time.Hour))
	for _, want := range []string{
		"Pick-up rate of ready handoffs: not shown, 4 ready is below the minimum of 10\n",
		"31k after (4 calls), the check is due on 2027-01-08 23:37 UTC\n",
		"median: 61k units (2 sessions, below the minimum of 10)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestUsageFreshStartReport_ShortLookBack(t *testing.T) {
	out, _ := freshReport(t, 4, switchedAt.Add(8*24*time.Hour), "--days", "9")
	if want := "not shown, --days does not reach back to 2026-12-25 23:37 UTC\n"; !strings.Contains(out, want) {
		t.Errorf("missing %q in\n%s", want, out)
	}
}

func TestUsageReportNamesUnreadableRecords(t *testing.T) {
	now := switchedAt.Add(8 * 24 * time.Hour)
	_, f := freshReport(t, 2, now)
	torn := f.transcript("torn")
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

func TestUsageFreshStartReport_NoSwitchInThisStore(t *testing.T) {
	_, f := freshReport(t, 4, switchedAt.Add(8*24*time.Hour))
	if err := os.Remove(usage.ThresholdsPath(f.store)); err != nil {
		t.Fatal(err)
	}
	out, err := executeUsageCmd("--transcripts", f.root)
	if want := "  Units per call: no comparison, no switch was seen in this store\n"; err != nil || !strings.Contains(out, want) {
		t.Errorf("%v: missing %q in\n%s", err, want, out)
	}
	if strings.Contains(out, "before (") || strings.Contains(out, "due on") {
		t.Errorf("a comparison is shown\n%s", out)
	}
}

// One delegate run with three cheap calls changes nothing for the person.
func TestUsageFreshStartReport_WorkerIsNoRootSession(t *testing.T) {
	_, f := freshReport(t, 0, switchedAt.Add(8*24*time.Hour))
	f.write(usage.ThresholdsPath(f.store), usage.ThresholdRecord{Event: usage.EventID("person", 250_000, 1), Time: switchedAt, Session: "person",
		Threshold: 250_000, Ordinal: 1, Root: true, Outcome: usage.OutcomeReached})
	f.write(f.transcript("person"), f.call("a", switchedAt.Add(-time.Hour), 200_000, "/a"), f.call("b", switchedAt.Add(time.Hour), 200_000, "/a"))
	at := switchedAt.Add(2 * time.Hour)
	f.write(f.transcript("worker"), f.call("w1", at, 10_000, "/a"), f.call("w2", at, 10_000, "/a"), f.call("w3", at, 10_000, "/a"))
	if _, err := delegationledger.NewStore(f.store).Open(delegationledger.Record{Mode: delegationledger.ModeOneshot, Harness: "claude-print", Started: at, WorkerSessions: []string{"worker"}}); err != nil {
		t.Fatal(err)
	}
	out, err := executeUsageCmd("--transcripts", f.root)
	if want := "200k before (1 calls), 200k after (1 calls), change +0%\n"; err != nil || !strings.Contains(out, want) {
		t.Errorf("%v: missing %q in\n%s", err, want, out)
	}
}

// A new store: another project's cheaper calls are no "before" of its switch.
func TestUsageFreshStartReport_OtherProjectsGiveNoComparison(t *testing.T) {
	_, f := freshReport(t, 0, switchedAt.Add(8*24*time.Hour))
	f.write(usage.ThresholdsPath(f.store), usage.ThresholdRecord{Event: usage.EventID("person", 250_000, 1), Time: switchedAt, Session: "person",
		Threshold: 250_000, Ordinal: 1, Root: true, Outcome: usage.OutcomeReached})
	f.write(f.transcript("person"), f.call("a", switchedAt.Add(time.Hour), 100_000, "/a"))
	f.write(filepath.Join(f.root, "-other", "cheap.jsonl"), `{"type":"user","cwd":"/other"}`, f.call("b", switchedAt.Add(-time.Hour), 50_000, "/a"))
	for _, args := range [][]string{nil, {"--this-project"}} {
		out, err := executeUsageCmd(append([]string{"--transcripts", f.root}, args...)...)
		if want := "(2027-01-01 23:37 UTC): no calls before, 100k after (1 calls)\n"; err != nil || !strings.Contains(out, want) {
			t.Errorf("%v %v: missing %q in\n%s", args, err, want, out)
		}
	}
}

func TestUsageFreshStartReport_StoreThatAsks(t *testing.T) {
	_, f := freshReport(t, 4, switchedAt.Add(8*24*time.Hour))
	f.write(filepath.Join(f.store, "config.json"), `{"usage":{"fresh_start":"ask"}}`)
	out, err := executeUsageCmd("--transcripts", f.root)
	if want := "change -88% (this store asks, it does not switch by default)\n"; err != nil || !strings.Contains(out, want) {
		t.Errorf("%v: missing %q in\n%s", err, want, out)
	}
}

// The report and the design page name the same exceptions, each of them, for both
// rules.
func TestNotes_NameEveryExceptionOfThePage(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "design", "fresh-start.md"))
	if err != nil {
		t.Fatal(err)
	}
	page, note := string(data), rootSessionNote()
	if strings.Contains(note, "7 days after the run ended") {
		t.Error("the sweep delay is configurable")
	}
	_, list, _ := strings.Cut(page, "so they count as root sessions:\n\n")
	list, _, _ = strings.Cut(list, "\n\n")
	if want := "- " + strings.Join(usage.RootExceptions, "\n- "); list != want {
		t.Errorf("the page lists\n%s\nwant\n%s", list, want)
	}
	if !strings.Contains(page, "\n"+note+"\n") {
		t.Errorf("the page's sample does not hold the note\n%s", note)
	}
	_, list, _ = strings.Cut(page, "The rule gets these wrong:\n\n")
	list, _, _ = strings.Cut(list, "\n\n")
	if want := "- " + strings.Join(usage.ProjectExceptions, "\n- "); list != want {
		t.Errorf("the page lists\n%s\nwant\n%s", list, want)
	}
	if !strings.Contains(page, "\n"+projectNote()+"\n") {
		t.Errorf("the page's sample does not hold the note\n%s", projectNote())
	}
	for _, part := range []string{"claude -p", "another project", "removes its run folder"} {
		if !strings.Contains(note, part) {
			t.Errorf("the note leaves out %q: %s", part, note)
		}
	}
}
