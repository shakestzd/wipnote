package usage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// freshStore writes n fresh sessions whose first calls cost about units each,
// with the handoffs that led to them.
func freshStore(t *testing.T, n int, units int64, at time.Time) (store, root string) {
	t.Helper()
	store, root = t.TempDir(), t.TempDir()
	for i := range n {
		id := fmt.Sprintf("fresh%d", i)
		writeLines(t, filepath.Join(root, "-p", id+".jsonl"),
			`{"type":"user","message":{"content":"go on"}}`,
			assistantLine("m", at, units+int64(i-n/2)*100, 0, 0, 0, 0, false),
			assistantLine("m2", at, 5, 0, 0, 0, 0, false))
		if err := appendRecord(HandoffsPath(store), HandoffRecord{Session: "old", Consumed: id, Time: at}); err != nil {
			t.Fatal(err)
		}
	}
	return store, root
}

func TestEstimateFresh_FollowsTheMeasuredMedian(t *testing.T) {
	cfg := DefaultConfig()
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	now := eventT0.Add(time.Hour)
	got, bad := EstimateFresh(store, root, cfg, false, now)
	agg, err := Scan(ScanOptions{Root: root, Since: now.Add(-Window)})
	if err != nil || len(bad) != 0 {
		t.Fatal(err, bad)
	}
	median := agg.FreshStart(ReadFreshLog(store), now.Add(-Window), now).FirstCall.Median
	if got.Sessions != MinSample || median != 90_000 || got.Units < median*0.75 || got.Units > median*1.25 {
		t.Errorf("estimate %+v, measured median %v", got, median)
	}
	if want := "~90k units (measured median of 10 fresh sessions)"; got.String() != want {
		t.Errorf("shown as %q, want %q", got, want)
	}
	// The window counts here too.
	if late, _ := EstimateFresh(store, root, cfg, false, eventT0.Add(Window+time.Hour)); late.Sessions != 0 {
		t.Errorf("an old sample counts: %+v", late)
	}
}

func TestEstimateFresh_ConfiguredBelowTheMinimum(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FreshSessionTokens = 40_000
	store, root := freshStore(t, MinSample-1, 90_000, eventT0)
	got, _ := EstimateFresh(store, root, cfg, false, eventT0.Add(time.Hour))
	if got.Sessions != 0 || got.Units != 50_000 || got.String() != "~50k units (configured estimate)" {
		t.Errorf("estimate = %+v %s", got, got)
	}
	if hour, _ := EstimateFresh(store, root, cfg, true, eventT0.Add(time.Hour)); hour.Units != 80_000 {
		t.Errorf("a 1-hour cache costs 2 units a token: %+v", hour)
	}
}
