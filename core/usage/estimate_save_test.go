package usage

import (
	"errors"
	"os"
	"testing"
	"time"
)

// leftTemps writes what killed writers left at each age before now, and
// returns the paths.
func leftTemps(t *testing.T, store string, now time.Time, ages ...time.Duration) []string {
	t.Helper()
	paths := make([]string, len(ages))
	for i, age := range ages {
		paths[i] = estimateFile(store) + ".tmp.123." + string(rune('1'+i))
		at := now.Add(-age)
		if err := errors.Join(os.WriteFile(paths[i], []byte("{"), 0o644), os.Chtimes(paths[i], at, at)); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestEstimateFresh_NextWriteRemovesALeftoverTempFile(t *testing.T) {
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	now := eventT0.Add(time.Hour)
	left := leftTemps(t, store, now, estimateMaxAge+time.Second, estimateMaxAge-time.Second)
	if got, bad := EstimateFresh(store, root, DefaultConfig(), false, now); got.Units != 90_000 || len(bad) != 0 {
		t.Fatalf("%+v %v", got, bad)
	}
	if exists(left[0]) || !exists(left[1]) || !exists(estimateFile(store)) {
		t.Errorf("old one left: %v, young one left: %v, saved: %v", exists(left[0]), exists(left[1]), exists(estimateFile(store)))
	}
}
