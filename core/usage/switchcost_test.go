package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A new store and another project with cheaper calls in the week before: that
// project never saw this store's switch, so its calls say nothing about it.
func TestUnitsPerCall_CountsThisProjectOnly(t *testing.T) {
	store, root := t.TempDir(), t.TempDir()
	if err := AppendThreshold(store, opened("person", 250_000, 1, storeSwitch)); err != nil {
		t.Fatal(err)
	}
	writeLines(t, projectTranscript(root, store, "person"), startedIn(filepath.Dir(store)), assistantLine("a", storeSwitch.Add(time.Hour), 100_000, 0, 0, 0, 0, false))
	writeLines(t, filepath.Join(root, "-other", "cheap.jsonl"), startedIn("/other"),
		assistantLine("b", storeSwitch.Add(-time.Hour), 50_000, 0, 0, 0, 0, false),
		assistantLine("c", storeSwitch.Add(time.Hour), 50_000, 0, 0, 0, 0, false))
	since, now := storeSwitch.Add(-20*24*time.Hour), storeSwitch.Add(8*24*time.Hour)
	for name, scanned := range map[string]*Project{"all projects scanned": nil, "this project scanned": ProjectOf(filepath.Dir(store))} {
		agg, err := Scan(ScanOptions{Root: root, Since: since, Project: scanned})
		if err != nil {
			t.Fatal(err)
		}
		got := agg.FreshStart(ReadFreshLog(store), since, now).Cost
		if got.Compared || got.Change != 0 || got.Before.Calls != 0 || got.After != (SpanCost{Calls: 1, Units: 100_000, UnitsPerCall: 100_000}) {
			t.Errorf("%s: %+v, want this project's one call and no comparison", name, got)
		}
	}
}

// The mode says what the switch time means: a store that asks records events
// and never switches by default.
func TestSwitchCost_SaysWhetherTheStoreAsks(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no user config
	for mode, asks := range map[string]bool{"": false, `"auto"`: false, `"off"`: false, `"ask"`: true, `"oops"`: true} {
		store := filepath.Join(t.TempDir(), ".wipnote")
		if err := AppendThreshold(store, opened("s", 250_000, 1, storeSwitch)); err != nil {
			t.Fatal(err)
		}
		if mode != "" {
			if err := os.WriteFile(filepath.Join(store, "config.json"), []byte(`{"usage":{"fresh_start":`+mode+`}}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got := newAggregate().FreshStart(ReadFreshLog(store), storeSwitch, storeSwitch.Add(time.Hour)).Cost
		if got.Asks != asks {
			t.Errorf("fresh_start %s: asks = %v, want %v", mode, got.Asks, asks)
		}
	}
}

// The earliest event is the switch, unless its time cannot be right: no time
// at all, or one from before any release could record an event.
func TestSwitchedAt_IsTheFirstPossibleEventTime(t *testing.T) {
	event := func(at time.Time, root bool) ThresholdRecord {
		r := opened("s", 250_000, 1, at)
		r.Root = root
		return r
	}
	wrongClock := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	later := storeSwitch.Add(time.Hour)
	for name, c := range map[string]struct {
		log  []ThresholdRecord
		want time.Time // zero: no switch was seen
	}{
		"the earliest wins in any order":   {[]ThresholdRecord{event(later, true), event(storeSwitch, true)}, storeSwitch},
		"a worker's event counts":          {[]ThresholdRecord{event(later, true), event(storeSwitch, false)}, storeSwitch},
		"without a time":                   {[]ThresholdRecord{event(time.Time{}, true), event(storeSwitch, true)}, storeSwitch},
		"only one without a time":          {[]ThresholdRecord{event(time.Time{}, true)}, time.Time{}},
		"a clock that was wrong":           {[]ThresholdRecord{event(wrongClock, true), event(storeSwitch, true)}, storeSwitch},
		"only a clock that was wrong":      {[]ThresholdRecord{event(wrongClock, true)}, time.Time{}},
		"just before the floor":            {[]ThresholdRecord{event(firstEventPossible.Add(-time.Second), true)}, time.Time{}},
		"at the floor, in some other zone": {[]ThresholdRecord{event(firstEventPossible.In(time.FixedZone("", -5*3600)), true)}, firstEventPossible},
	} {
		at, ok := FreshLog{Thresholds: c.log}.SwitchedAt()
		if !at.Equal(c.want) || ok == c.want.IsZero() {
			t.Errorf("%s: %v %v, want %v", name, at, ok, c.want)
		}
	}
}
