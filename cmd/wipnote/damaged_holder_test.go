package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
)

// Nobody can tell who has an item whose holder is damaged, so a start is
// refused and names the file. Other items still start.
func TestStartRefusesItemWithDamagedHolder(t *testing.T) {
	p, id := taskSessionFixture(t)
	path := filepath.Join(claimLedgerStore(p.ProjectDir).Dir(), "holder-"+id+".json")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte("<<<<<<< HEAD\n"), 0o600))
	err := runWiSetStatus("feature", id, "in-progress")
	if !errors.Is(err, claimledger.ErrDamagedHolder) || !strings.Contains(err.Error(), filepath.Base(path)) {
		t.Fatalf("start of a damaged item: %v", err)
	}
}

func TestDamagedHolderReportedOnce(t *testing.T) {
	diag := captureQuestionStderr(t)
	err := errors.New("holder " + t.TempDir())
	reportDamagedHolder(err)
	reportDamagedHolder(err)
	if got := strings.Count(diag.String(), err.Error()); got != 1 {
		t.Fatalf("reported %d times: %s", got, diag)
	}
}
