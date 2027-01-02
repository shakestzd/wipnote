package usage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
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

// A reader that has the old file open keeps all of it: the new one takes its
// place and is not written over it.
func TestEstimateFresh_ReplacesTheSavedValueInOneStep(t *testing.T) {
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	now := eventT0.Add(time.Hour)
	EstimateFresh(store, root, DefaultConfig(), false, now)
	old, err := os.ReadFile(estimateFile(store))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(estimateFile(store))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	EstimateFresh(store, root, DefaultConfig(), false, now.Add(2*estimateMaxAge))
	if saved, err := os.ReadFile(estimateFile(store)); err != nil || string(saved) == string(old) {
		t.Fatalf("nothing new was saved: %v %s", err, saved)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != string(old) {
		t.Errorf("the open file now holds %q (%v), want %q", got, err, old)
	}
}

// A container worker writes only files it alone owns: it measures, and leaves
// the shared folder as it is.
func TestEstimateFresh_ContainerWorkerSavesNothing(t *testing.T) {
	store, root := freshStore(t, MinSample, 90_000, eventT0)
	now := eventT0.Add(time.Hour)
	left := leftTemps(t, store, now, 2*estimateMaxAge)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	t.Setenv(containerwrite.RunEnv, "dlg-0123456789ab")
	got, bad := EstimateFresh(store, root, DefaultConfig(), false, now)
	if got.Units != 90_000 || len(bad) != 0 {
		t.Errorf("%+v %v, want the measured value", got, bad)
	}
	if exists(estimateFile(store)) || !exists(left[0]) {
		t.Errorf("saved: %v, temp file of a writer on the host kept: %v", exists(estimateFile(store)), exists(left[0]))
	}
}

// A store without records has no usage folder, and asking makes none.
func TestEstimateFresh_MakesNoUsageFolder(t *testing.T) {
	for _, place := range []string{"", containerwrite.PlaceContainer} {
		t.Setenv(containerwrite.PlaceEnv, place)
		t.Setenv(containerwrite.RunEnv, "dlg-0123456789ab")
		store := t.TempDir()
		if got, bad := EstimateFresh(store, t.TempDir(), DefaultConfig(), false, eventT0); got.Sessions != 0 || len(bad) != 0 {
			t.Errorf("place %q: %+v %v", place, got, bad)
		}
		if exists(filepath.Dir(estimateFile(store))) {
			t.Errorf("place %q: a usage folder was made", place)
		}
	}
}
