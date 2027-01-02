package usage

import (
	"fmt"
	"os"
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

// estimateFile is where the store keeps the measured value.
func estimateFile(store string) string { return filepath.Join(store, "usage", "fresh-estimate.jsonl") }

// measuredOnce is a store that measured its first-call cost at now and whose
// transcripts are gone since, so only the saved value can still give that cost.
func measuredOnce(t *testing.T, now time.Time) (store, root string) {
	t.Helper()
	store, root = freshStore(t, MinSample, 90_000, now.Add(-time.Hour))
	if got, bad := EstimateFresh(store, root, DefaultConfig(), false, now); got.Sessions != MinSample || len(bad) != 0 {
		t.Fatalf("first measurement: %+v %v", got, bad)
	}
	if err := os.RemoveAll(filepath.Join(root, "-p")); err != nil {
		t.Fatal(err)
	}
	return store, root
}

// Each case has its own store: a case that measures again saves what it found.
func TestEstimateFresh_ReusesTheMeasuredValueForAWhile(t *testing.T) {
	now := eventT0
	for _, c := range []struct {
		name    string
		age     time.Duration
		oneHour bool // the caller's cache, which the value does not depend on
		reused  bool
	}{
		{"before it was measured", -time.Nanosecond, false, false},
		{"at once", 0, false, true},
		{"at once, for a 1-hour cache", 0, true, true},
		{"just before the maximum age", time.Hour - time.Nanosecond, false, true},
		{"at the maximum age", time.Hour, false, false},
		{"just after the maximum age", time.Hour + time.Nanosecond, false, false},
		{"a day later", 24 * time.Hour, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			store, root := measuredOnce(t, now)
			got, bad := EstimateFresh(store, root, DefaultConfig(), c.oneHour, now.Add(c.age))
			if reused := got.Sessions == MinSample && got.Units == 90_000; reused != c.reused || len(bad) != 0 {
				t.Errorf("%+v %v, saved value used: %v, want %v", got, bad, reused, c.reused)
			}
		})
	}
}

// Another transcript folder has its own fresh sessions.
func TestEstimateFresh_SavedValueBelongsToItsTranscripts(t *testing.T) {
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	now := eventT0.Add(time.Hour)
	EstimateFresh(store, root, DefaultConfig(), false, now)
	if _, err := os.Stat(estimateFile(store)); err != nil {
		t.Fatal("no value was saved:", err)
	}
	if got, _ := EstimateFresh(store, t.TempDir(), DefaultConfig(), false, now); got.Sessions != 0 {
		t.Errorf("an empty folder gives %+v", got)
	}
}

func TestEstimateFresh_BrokenSavedValueIsReportedAndMeasuredAgain(t *testing.T) {
	now := eventT0.Add(time.Hour)
	for name, text := range map[string]string{"torn": `{"measured":`, "empty": "", "impossible": `{"measured":"2027-01-01T12:59:00Z","sessions":-4,"median_units":-1}`} {
		store, root := freshStore(t, MinSample, 90_000, eventT0)
		if err := os.WriteFile(estimateFile(store), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		got, bad := EstimateFresh(store, root, DefaultConfig(), false, now)
		if got.Units != 90_000 || len(bad) != 1 || bad[0].Path != estimateFile(store) {
			t.Errorf("%s: %+v, reported %v", name, got, bad)
		}
		if got, bad = EstimateFresh(store, root, DefaultConfig(), false, now); got.Units != 90_000 || len(bad) != 0 {
			t.Errorf("%s: not repaired: %+v %v", name, got, bad)
		}
	}
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	if err := os.MkdirAll(filepath.Join(estimateFile(store), "x"), 0o755); err != nil { // neither read nor written
		t.Fatal(err)
	}
	got, bad := EstimateFresh(store, root, DefaultConfig(), false, now)
	if got.Units != 90_000 || len(bad) != 2 || bad[0].Path != estimateFile(store) || bad[1].Path != estimateFile(store) {
		t.Errorf("a folder in its place: %+v, reported %v", got, bad)
	}
	if left, _ := filepath.Glob(filepath.Join(store, "usage", "*.tmp*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestEstimateFresh_ReportsATranscriptFolderItCannotList(t *testing.T) {
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	now := eventT0.Add(time.Hour)
	file := filepath.Join(root, "file")
	writeLines(t, file, "not a folder")
	got, bad := EstimateFresh(store, file, DefaultConfig(), false, now)
	if got.Sessions != 0 || len(bad) != 1 || bad[0].Path != file {
		t.Errorf("estimate %+v, reported %v, want the configured value and %s", got, bad, file)
	}
	if _, err := os.Stat(estimateFile(store)); err == nil {
		t.Error("the failure was saved as a measured value")
	}
}

func TestFirstCallSkipsIncompleteJSON(t *testing.T) {
	root := t.TempDir()
	broken := assistantLine("broken", eventT0, 80000, 0, 0, 0, 0, false)
	writeLines(t, filepath.Join(root, "-p", "session.jsonl"), broken[:len(broken)-1])
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, bad := firstCall(root, dirs, "session"); ok || bad != nil {
		t.Fatalf("incomplete call counted: %v %v", ok, bad)
	}
}
