package oplog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCopyChanges_RejectsAClockTooFarAhead(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if _, err := Record(a, "feat-1", item("todo", nil)); err != nil {
		t.Fatal(err)
	}
	from, to := Dir(a, "feat-1"), Dir(b, "feat-1")
	// Seen from two days ago, the change is dated two days ahead.
	n, rejected, err := CopyChanges(from, to, "feat-1", time.Now().Add(-48*time.Hour))
	if err != nil || n != 0 || len(rejected) != 1 || !strings.Contains(rejected[0], "future") {
		t.Fatalf("copied %d, rejected %v, err=%v", n, rejected, err)
	}
	if n, rejected, err = CopyChanges(from, to, "feat-1", time.Now()); err != nil || n != 1 || len(rejected) != 0 {
		t.Fatalf("copied %d, rejected %v, err=%v", n, rejected, err)
	}
	if n, _, _ = CopyChanges(from, to, "feat-1", time.Now()); n != 0 {
		t.Errorf("a second copy took %d file(s)", n)
	}
	// A change filed under another item's folder is refused.
	other := Dir(b, "feat-2")
	if n, rejected, _ = CopyChanges(from, other, "feat-2", time.Now()); n != 0 || len(rejected) != 1 {
		t.Errorf("copied %d, rejected %v", n, rejected)
	}
	if _, err := os.Stat(filepath.Join(b, dirName, replicaFile)); !os.IsNotExist(err) {
		t.Errorf("the replica file was copied (err=%v)", err)
	}
}
