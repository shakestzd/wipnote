package sessionledger

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionIDs(t *testing.T) {
	good := `<tr id="` + sidA + `" data-session-id="` + sidA + `" data-start="2026-12-29T10:00:00.000000000Z"></tr>` + "\n"
	badTime := `<tr id="` + sidB + `" data-session-id="` + sidB + `" data-start="yesterday"></tr>` + "\n"
	run := `<tr data-run-of="` + sidC + `" data-run-event="start" data-start="never"></tr>` + "\n"
	for _, tc := range []struct {
		name, file string
		want       []string // nil: the ids cannot be trusted
	}{
		{"rows that do not parse still count", ledgerHeader + good + badTime + run + ledgerFooter, []string{sidA, sidB, sidC}},
		{"empty id", ledgerHeader + good + `<tr id="x" data-session-id=" "></tr>` + "\n" + ledgerFooter, nil},
		{"no id", ledgerHeader + good + `<tr data-start="x"></tr>` + "\n" + ledgerFooter, nil},
		{"id that is no session id", ledgerHeader + `<tr data-session-id="0f8f"></tr>` + "\n" + ledgerFooter, nil},
		{"torn row swallows the next one", ledgerHeader + `<tr data-sessi` + good + ledgerFooter, nil},
		{"cut off", ledgerHeader + good, nil},
		{"emptied file", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testStore(t)
			if err := os.MkdirAll(filepath.Dir(s.Path()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(s.Path(), []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
			ids, err := s.SessionIDs()
			if tc.want == nil {
				if err == nil {
					t.Fatalf("ids = %v, want an error", ids)
				}
				return
			}
			if err != nil || len(ids) != len(tc.want) {
				t.Fatalf("ids = %v, %v, want %v", ids, err, tc.want)
			}
			for _, id := range tc.want {
				if !ids[id] {
					t.Errorf("ids lack %s", id)
				}
			}
		})
	}
	s := testStore(t)
	if ids, err := s.SessionIDs(); err != nil || len(ids) != 0 {
		t.Errorf("no ledger yet: ids = %v, %v", ids, err)
	}
	mustOpen(t, s, sidA, time.Now())
	if ids, err := s.SessionIDs(); err != nil || !ids[sidA] {
		t.Errorf("a written ledger: ids = %v, %v", ids, err)
	}
}
