package usage

import (
	"os"
	"strings"
	"testing"
	"time"
)

var eventT0 = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// opened is the record that opens an event; then is a later record of it.
func opened(session string, threshold, ordinal int, at time.Time) ThresholdRecord {
	return ThresholdRecord{Event: EventID(session, threshold, ordinal), Time: at, Session: session, Threshold: threshold,
		Ordinal: ordinal, Root: true, Context: int64(threshold), Outcome: OutcomeReached}
}

func then(r ThresholdRecord, minutes int, o Outcome, reason string) ThresholdRecord {
	return r.With(o, reason, r.Time.Add(time.Duration(minutes)*time.Minute))
}

func ready(r ThresholdRecord, minutes int) HandoffRecord {
	return HandoffRecord{Event: r.Event, Session: r.Session, Path: "/h.md", Time: r.Time.Add(time.Duration(minutes) * time.Minute)}
}

func taken(r ThresholdRecord, minutes int, by string) HandoffRecord {
	h := ready(r, minutes)
	h.Consumed = by
	return h
}

func TestCurrentThreshold_OneEventPerCrossing(t *testing.T) {
	first, open := CurrentThreshold(nil, "s", 250_000)
	if open || first.Event != EventID("s", 250_000, 1) {
		t.Fatalf("first crossing: %+v open=%v", first, open)
	}
	log := []ThresholdRecord{opened("s", 250_000, 1, eventT0), opened("other", 250_000, 1, eventT0)}
	log = append(log, then(log[0], 1, OutcomeHeld, "x"), then(log[0], 2, OutcomeReturned, "expired"))
	if cur, open := CurrentThreshold(log, "s", 250_000); !open || cur.Ordinal != 1 {
		t.Errorf("a retry opened another event: %+v open=%v", cur, open)
	}
	if next, open := CurrentThreshold(log, "s", 500_000); open || next.Event != EventID("s", 500_000, 1) {
		t.Errorf("the next threshold is an event of its own: %+v", next)
	}
	log = append(log, then(log[0], 3, OutcomeBelow, "compacted"))
	if next, open := CurrentThreshold(log, "s", 250_000); open || next.Event != EventID("s", 250_000, 2) {
		t.Errorf("the second crossing: %+v open=%v", next, open)
	}
	if evs := OpenThresholds(log, "s"); len(evs) != 0 {
		t.Errorf("closed event still open: %+v", evs)
	}
}

func TestThresholdEvents_OutcomeIsTheFurthestStep(t *testing.T) {
	e := opened("s", 250_000, 1, eventT0)
	for name, tc := range map[string]struct {
		log    []ThresholdRecord
		hand   []HandoffRecord
		want   Outcome
		reason string
	}{
		"reached only":                 {want: OutcomeReached},
		"not ready":                    {log: []ThresholdRecord{then(e, 1, OutcomeNotReady, "no next action")}, want: OutcomeNotReady, reason: "no next action"},
		"ready after not ready":        {log: []ThresholdRecord{then(e, 1, OutcomeNotReady, "x")}, hand: []HandoffRecord{ready(e, 2)}, want: OutcomeReady},
		"handoff not written":          {log: []ThresholdRecord{then(e, 1, OutcomeFailed, "disk full")}, want: OutcomeFailed, reason: "disk full"},
		"held, handoff refreshed":      {log: []ThresholdRecord{then(e, 2, OutcomeHeld, "w")}, hand: []HandoffRecord{ready(e, 1), ready(e, 3)}, want: OutcomeHeld, reason: "w"},
		"returned":                     {log: []ThresholdRecord{then(e, 2, OutcomeHeld, "w"), then(e, 3, OutcomeReturned, "expired")}, want: OutcomeReturned, reason: "expired"},
		"kept, then the prompt return": {log: []ThresholdRecord{then(e, 2, OutcomeKept, "keep"), then(e, 3, OutcomeReturned, "cancelled")}, want: OutcomeKept, reason: "keep"},
		"taken after the prompt return": {log: []ThresholdRecord{then(e, 3, OutcomeReturned, "expired")},
			hand: []HandoffRecord{ready(e, 1), taken(e, 4, "new")}, want: OutcomeTaken, reason: "session new took the handoff"},
		"fell below": {log: []ThresholdRecord{then(e, 3, OutcomeBelow, "compacted")}, hand: []HandoffRecord{ready(e, 1)}, want: OutcomeReady},
	} {
		got := ThresholdEvents(append([]ThresholdRecord{e}, tc.log...), tc.hand)
		if len(got) != 1 || got[0].Outcome != tc.want || tc.reason != "" && got[0].Reason != tc.reason {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestReadThresholds_ReportsWhatItCannotRead(t *testing.T) {
	store := t.TempDir()
	if recs, bad := ReadThresholds(store); len(recs)+len(bad) != 0 {
		t.Fatalf("no log yet: %v %v", recs, bad)
	}
	e := opened("s", 250_000, 1, eventT0)
	if err := AppendThreshold(store, e); err != nil {
		t.Fatal(err)
	}
	writeLines(t, ThresholdsPath(store), "{torn", `{"ts":"2027-01-05T12:00:00Z"}`)
	if err := AppendThreshold(store, then(e, 1, OutcomeHeld, "w")); err != nil {
		t.Fatal(err)
	}
	recs, bad := ReadThresholds(store)
	if len(recs) != 2 || recs[0] != e || recs[1].Event != e.Event {
		t.Errorf("records = %+v", recs)
	}
	if len(bad) != 1 || bad[0].Path != ThresholdsPath(store) || bad[0].Line != 2 || bad[0].Lines != 2 {
		t.Errorf("unreadable = %+v", bad)
	}
}

func TestReadHandoffs_ReportsAnUnreadableFile(t *testing.T) {
	store := t.TempDir()
	if err := os.MkdirAll(HandoffsPath(store), 0o755); err != nil { // a folder where the log belongs
		t.Fatal(err)
	}
	if _, bad := ReadHandoffs(store); len(bad) != 1 || !strings.Contains(bad[0].String(), HandoffsPath(store)) {
		t.Errorf("unreadable = %+v", bad)
	}
}

func TestOutcomeOrderAndCoverage(t *testing.T) {
	want := []Outcome{"taken", "kept", "returned", "held", "ready", "failed", "not_ready", "reached"}
	ranks := []int{4, 3, 2, 2, 1, 1, 1, 0}
	if len(Outcomes) != len(want) {
		t.Fatal(Outcomes)
	}
	var events []ThresholdEvent
	for _, o := range want {
		events = append(events, ThresholdEvent{ThresholdRecord: ThresholdRecord{Outcome: o}})
	}
	var report FreshReport
	report.countEvents(events, nil)
	total := 0
	for _, entry := range report.Outcomes {
		total += entry.Events
	}
	if total != len(want) || total != report.Events {
		t.Fatalf("counted %d of %d events", total, report.Events)
	}
	for i, o := range want {
		if Outcomes[i] != o || o.rank() != ranks[i] {
			t.Errorf("outcome %d: %s, rank %d", i, Outcomes[i], o.rank())
		}
	}
}
