package delegationledger

import (
	"bytes"
	"os"
	"testing"
)

// A cut inside the first row leaves a table without rows, which must not read
// as "no runs".
func TestReadAllStrict_RefusesALedgerCutShort(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, interactiveRow("dlg-00000000c0de", "", t0))
	whole, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if recs, err := s.ReadAllStrict(); err != nil || len(recs) != 1 {
		t.Fatalf("whole file: %v, %v; want one run", recs, err)
	}
	row := bytes.Index(whole, []byte("<tr id="))
	for name, end := range map[string]int{
		"before the first row": row,
		"inside the first row": row + 40,
		"after the last row":   len(whole) - len(ledgerFooter),
		"inside the footer":    len(whole) - 5,
	} {
		if err := os.WriteFile(s.Path(), whole[:end], 0o644); err != nil {
			t.Fatal(err)
		}
		if recs, err := s.ReadAllStrict(); err == nil {
			t.Errorf("cut %s: read as %d runs, want an error", name, len(recs))
		}
	}
}
