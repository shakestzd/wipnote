package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// readCall is one API call that reads files.
func readCall(id string, at time.Time, files ...string) string {
	blocks := ""
	for i, f := range files {
		if i > 0 {
			blocks += ","
		}
		blocks += fmt.Sprintf(`{"type":"tool_use","id":"%s-%d","name":"Read","input":{"file_path":%q}}`, id, i, f)
	}
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"content":[%s],"usage":{"input_tokens":1000}}}`, at.Format(time.RFC3339Nano), id, blocks)
}

func TestPickUp_RootReadyEventsAboveTheMinimum(t *testing.T) {
	since, now := eventT0.Add(-time.Hour), eventT0.Add(48*time.Hour)
	var log FreshLog
	add := func(i int, root, isTaken bool, at time.Time) {
		e := opened(fmt.Sprintf("s%d", i), 250_000, 1, at)
		e.Root = root
		log.Thresholds = append(log.Thresholds, e, then(e, 1, OutcomeHeld, "w"), then(e, 2, OutcomeHeld, "again"))
		log.Handoffs = append(log.Handoffs, ready(e, 1), ready(e, 3)) // a retry writes the handoff again
		if isTaken {
			log.Handoffs = append(log.Handoffs, taken(e, 5, fmt.Sprintf("f%d", i)))
		}
	}
	for i := range MinSample - 1 {
		add(i, true, i < 6, eventT0)
	}
	add(100, false, true, eventT0)                 // a delegate
	add(101, true, true, since.Add(-24*time.Hour)) // before the window
	never := opened("never", 250_000, 1, eventT0)  // not ready
	log.Thresholds = append(log.Thresholds, never, then(never, 1, OutcomeNotReady, "x"))

	got := newAggregate().FreshStart(log, since, now)
	if got.PickUp.Ready != MinSample-1 || got.PickUp.Taken != 6 || got.PickUp.Enough || got.PickUp.Rate != 0 {
		t.Errorf("below the minimum no rate is given: %+v", got.PickUp)
	}
	add(MinSample, true, true, eventT0)
	got = newAggregate().FreshStart(log, since, now)
	if got.PickUp.Ready != 10 || got.PickUp.Taken != 7 || !got.PickUp.Enough || got.PickUp.Rate != 0.7 {
		t.Errorf("pick-up = %+v", got.PickUp)
	}
	want := []OutcomeCount{{OutcomeTaken, 8}, {OutcomeHeld, 3}, {OutcomeNotReady, 1}}
	if got.Events != 12 || got.DelegateEvents != 1 || fmt.Sprint(got.Outcomes) != fmt.Sprint(want) {
		t.Errorf("events=%d delegates=%d outcomes=%v, want %v", got.Events, got.DelegateEvents, got.Outcomes, want)
	}
}

func TestSwitchCost_SevenDaysEachSide(t *testing.T) {
	day := 24 * time.Hour
	root := t.TempDir()
	s := storeSwitch
	writeLines(t, filepath.Join(root, "-p", "a.jsonl"), startedIn("/p"),
		assistantLine("x0", s.Add(-8*day), 9_000_000, 0, 0, 0, 0, false), // too early
		assistantLine("x1", s.Add(-7*day), 40_000, 0, 0, 0, 0, false),
		assistantLine("x2", s.Add(-time.Second), 20_000, 0, 0, 0, 0, false),
		assistantLine("x3", s, 10_000, 0, 0, 0, 0, false),
		assistantLine("x3", s, 10_000, 0, 0, 0, 0, false),               // the same call, next block
		assistantLine("e1", s.Add(time.Hour), 0, 0, 0, 0, 0, false),     // an API error, no call
		assistantLine("x4", s.Add(7*day), 9_000_000, 0, 0, 0, 0, false)) // too late
	writeLines(t, filepath.Join(root, "-p", "a", "subagents", "agent-1.jsonl"), assistantLine("sub", s, 500, 0, 0, 0, 0, false))
	// The switch is the earliest event of the store, whatever the order of the log.
	log := FreshLog{Project: ProjectOf("/p"), Thresholds: []ThresholdRecord{opened("later", 250_000, 1, s.Add(time.Hour)), opened("a", 250_000, 1, s)}}
	cost := func(log FreshLog, since, now time.Time) SwitchCost {
		agg, err := Scan(ScanOptions{Root: root, Since: since})
		if err != nil {
			t.Fatal(err)
		}
		return agg.FreshStart(log, since, now).Cost
	}
	got := cost(log, s.Add(-20*day), s.Add(8*day))
	if got.Before.Calls != 2 || got.Before.UnitsPerCall != 30_000 || got.After.Calls != 1 || got.After.UnitsPerCall != 10_000 {
		t.Errorf("cost = %+v", got)
	}
	if got.Status != CompareDone || got.Change > -0.66 || got.Change < -0.67 {
		t.Errorf("status %q change %v", got.Status, got.Change)
	}
	if got = cost(log, s.Add(-20*day), s.Add(2*day)); got.Status != CompareRunning || got.Change != 0 || !got.Due.Equal(s.Add(7*day)) {
		t.Errorf("before the check is due: %+v", got)
	}
	if got = cost(log, s.Add(-3*day), s.Add(8*day)); got.Status != CompareCut || got.Change != 0 {
		t.Errorf("a shorter look-back cuts the first week: %+v", got)
	}
	if got = cost(FreshLog{}, s.Add(-20*day), s.Add(8*day)); got.Status != "none" || got.Compared || got.Before.Calls+got.After.Calls != 0 || !got.Switched.IsZero() {
		t.Errorf("a store without an event saw no switch: %+v", got)
	}
}

func TestFreshSessions_FirstCallAndRepeatedReads(t *testing.T) {
	root := t.TempDir()
	at := eventT0
	writeLines(t, filepath.Join(root, "-p", "old.jsonl"), readCall("o1", at.Add(-time.Hour), "/a.go", "/b.go"))
	writeLines(t, filepath.Join(root, "-p", "old", "subagents", "agent-1.jsonl"), readCall("os", at.Add(-time.Hour), "/sub.go"))
	lines := []string{
		assistantLine("err", at, 0, 0, 0, 0, 0, false),                    // an API error costs nothing
		assistantLine("side", at, 7, 0, 0, 0, 0, true),                    // a sidechain call is not the session's own
		readCall("f1", at, "/a.go", "/dir/../a.go", "/new.go", "/sub.go"), // 2 repeats
	}
	for i := 2; i <= FreshReadCalls; i++ {
		lines = append(lines, assistantLine(fmt.Sprintf("f%d", i), at.Add(time.Minute), 1, 0, 0, 0, 0, false))
	}
	lines = append(lines, readCall("late", at.Add(time.Hour), "/b.go")) // call 21
	writeLines(t, filepath.Join(root, "-p", "fresh.jsonl"), lines...)
	writeLines(t, filepath.Join(root, "-p", "orphan.jsonl"), readCall("p1", at, "/a.go"))
	since, now := at.Add(-24*time.Hour), at.Add(24*time.Hour)
	e := opened("old", 250_000, 1, at)
	log := FreshLog{Handoffs: []HandoffRecord{taken(e, 0, "fresh"), taken(e, 1, "fresh"),
		{Session: "no-transcript", Consumed: "orphan", Time: at}, {Session: "old", Consumed: "lost", Time: at}, {Session: "x", Consumed: "earlier", Time: since.Add(-time.Hour)}}}

	agg, err := Scan(ScanOptions{Root: root, Since: since})
	if err != nil {
		t.Fatal(err)
	}
	got := agg.FreshStart(log, since, now)
	if got.FirstCall.Sessions != 2 || got.FirstCall.Median != 1000 || got.FirstCall.Enough || got.NoTranscript != 1 {
		t.Errorf("first call = %+v, no transcript %d", got.FirstCall, got.NoTranscript)
	}
	want := FreshReads{Sessions: 2, Reads: 5, Median: 4, Compared: 4, Repeats: 2, SourceMissing: 1}
	if got.Reads != want {
		t.Errorf("reads = %+v, want %+v", got.Reads, want)
	}
}

// A file is the same file under each path that leads to it, and only what the
// source read before the fresh session took over can be read again.
func TestFreshReads_RepeatIsTheSameFileReadBefore(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, "real", "a.go")
	writeLines(t, file, "package a")
	writeLines(t, filepath.Join(repo, "worktree", "a.go"), "package a")
	if err := os.Symlink(filepath.Join(repo, "real"), filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}
	at := eventT0
	before, later := at.Add(-time.Hour), at.Add(3*time.Hour)
	for name, c := range map[string]struct {
		source  []string
		fresh   string
		repeats int
	}{
		"through a symlink":            {[]string{readCall("o", before, file)}, filepath.Join(repo, "link", "a.go"), 1},
		"a copy in a worktree":         {[]string{readCall("o", before, file)}, filepath.Join(repo, "worktree", "a.go"), 0},
		"gone since":                   {[]string{readCall("o", before, "/gone.go")}, "/x/../gone.go", 1},
		"read after the hand-over":     {[]string{readCall("o", later, file)}, file, 0},
		"read before and after it":     {[]string{readCall("o", before, file), readCall("o2", later, file)}, file, 1},
		"first through the other path": {[]string{readCall("o", before, filepath.Join(repo, "link", "a.go")), readCall("o2", later, file)}, file, 1},
	} {
		root := t.TempDir()
		writeLines(t, filepath.Join(root, "-p", "old.jsonl"), c.source...)
		writeLines(t, filepath.Join(root, "-p", "fresh.jsonl"), readCall("f", at.Add(4*time.Hour), c.fresh))
		log := FreshLog{Handoffs: []HandoffRecord{{Session: "old", Consumed: "fresh", Time: at}}}
		since, now := at.Add(-24*time.Hour), at.Add(24*time.Hour)
		agg, err := Scan(ScanOptions{Root: root, Since: since})
		if err != nil {
			t.Fatal(err)
		}
		if got := agg.FreshStart(log, since, now).Reads; got.Compared != 1 || got.Repeats != c.repeats {
			t.Errorf("%s: %+v, want %d repeat(s)", name, got, c.repeats)
		}
	}
}
