package sessionledger

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// A rewrite replaces the whole file, so without the lock it can erase a row that
// another process adds at the same time. An append adds one line and stays.
func TestRewriteNeedsLedgerLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := testStore(t)
	mustOpen(t, s, sidA, time.Now().Add(-time.Hour))
	if err := os.Remove(s.Path() + filelock.LockSuffix); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.Path()+filelock.LockSuffix, 0o755); err != nil {
		t.Fatal(err)
	}
	before := ledgerText(t, s)
	row := mustGet(t, s, sidA)
	for name, rewrite := range map[string]func() error{
		"pointer": func() error {
			_, err := s.Ensure(Record{SessionID: sidA, Harness: row.Harness, HarnessSessionID: sidA, StartedAt: time.Now()})
			return err
		},
		"enrich":  func() error { _, err := s.Enrich(sidA, Enrichment{ArchivePath: "archive/x.tar.gz"}); return err },
		"close":   func() error { return s.Close(sidA, time.Now()) },
		"correct": func() error { _, err := s.Correct(sidA, time.Now(), EndSourceLiveClose, false); return err },
		"retag":   func() error { _, err := s.RetagHarness(sidA, "codex", false); return err },
	} {
		if err := rewrite(); err == nil || !strings.Contains(err.Error(), "lock") {
			t.Errorf("%s: err = %v, want a lock error", name, err)
		}
		if ledgerText(t, s) != before {
			t.Fatalf("%s rewrote the ledger without the lock", name)
		}
	}
	mustOpen(t, s, sidB, time.Now())
	if _, ok, err := s.Get(sidB); err != nil || !ok {
		t.Errorf("a new session was not recorded: %v", err)
	}
}
