package sessionalias

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

func TestBoundedLockTimeoutLeavesNoWaiter(t *testing.T) {
	s, dir := newStore(t)
	release, err := filelock.GuardStrict(filepath.Join(dir, DirName, sid+".json"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := s.Bounded(50*time.Millisecond).Set(sid, "a name"); err == nil {
		t.Fatal("set took a held lock")
	}
	stacks := make([]byte, 1<<20)
	stacks = stacks[:runtime.Stack(stacks, true)]
	if strings.Contains(string(stacks), "sessionalias.(*Store).lock") {
		t.Errorf("a goroutine still waits for the lock:\n%s", stacks)
	}
}
