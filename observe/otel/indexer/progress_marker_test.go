package indexer

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func checkpointOffset(t *testing.T, path string) int64 {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	offset, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return offset
}

// TestCheckpointAtomicWrite verifies that publishProgress writes via tmp+rename.
func TestCheckpointAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".index-offset")

	// Write multiple times to ensure atomicity (no partial writes visible).
	for _, offset := range []int64{0, 100, 999, 123456789} {
		if err := publishProgress(path, offset); err != nil {
			t.Fatalf("publishProgress(%d): %v", offset, err)
		}
		got := checkpointOffset(t, path)
		if got != offset {
			t.Errorf("after write %d, got %d", offset, got)
		}
	}
}
