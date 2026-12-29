package sessionledger

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Rows that this version cannot read. The first one still names its session,
// and orphan cleanup protects that session only while the row exists.
const (
	rowBadStart = `<tr id='` + sidB + `' data-session-id="` + sidB + `" data-start="yesterday" data-own="a &amp; b"><td>by   hand</td></tr>` + "\n"
	rowItsRun   = `<tr data-run-of="` + sidB + `" data-run-event="start" data-start="2026-08-09T12:00:00Z"><td>run</td></tr>` + "\n"
	rowBadRun   = `<tr data-run-of="` + sidA + `" data-run-event="pause" data-start="2026-08-09T12:00:00Z"></tr>` + "\n"
	rowNoID     = `<tr data-start="2026-08-09T12:00:00Z"><td>no id</td></tr>` + "\n"
)

var ledgerRewrites = map[string]func(s *Store, end time.Time) error{
	"pointer": func(s *Store, _ time.Time) error {
		row, _, err := s.Get(sidA)
		if err != nil {
			return err
		}
		_, err = s.Ensure(Record{SessionID: sidA, Harness: row.Harness, HarnessSessionID: sidA, StartedAt: row.StartedAt})
		return err
	},
	"close": func(s *Store, end time.Time) error { return s.Close(sidA, end) },
	"enrich": func(s *Store, _ time.Time) error {
		_, err := s.Enrich(sidA, Enrichment{ArchivePath: "archive/x.tar.gz"})
		return err
	},
	"correct": func(s *Store, end time.Time) error {
		_, err := s.Correct(sidA, end, EndSourceLiveClose, false)
		return err
	},
	"retag": func(s *Store, _ time.Time) error { _, err := s.RetagHarness(sidA, "codex", false); return err },
}

func writeLedger(t *testing.T, s *Store, text string) {
	t.Helper()
	if err := os.WriteFile(s.Path(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRewriteKeepsRowsItCannotRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	start := time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC)
	unread := []string{rowBadStart, rowItsRun, rowBadRun, rowNoID}
	for name, rewrite := range ledgerRewrites {
		t.Run(name, func(t *testing.T) {
			s := testStore(t)
			mustOpen(t, s, sidA, start)
			own := strings.TrimSuffix(strings.TrimPrefix(ledgerText(t, s), ledgerHeader), ledgerFooter)
			// The unread rows stand before, and after, the row that changes.
			writeLedger(t, s, ledgerHeader+rowBadStart+rowItsRun+own+rowBadRun+rowNoID+ledgerFooter)
			if err := rewrite(s, start.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			after := ledgerText(t, s)
			if strings.Contains(after, own) {
				t.Fatal("the update changed nothing")
			}
			// A second rewrite must neither lose nor repeat a kept row.
			if _, err := s.Enrich(sidA, Enrichment{Events: 7}); err != nil {
				t.Fatal(err)
			}
			mustOpen(t, s, sidC, start.Add(2*time.Hour))
			after = ledgerText(t, s)
			for _, row := range unread {
				if n := strings.Count(after, row); n != 1 {
					t.Errorf("ledger holds %d copies of %q", n, row)
				}
			}
			if strings.Index(after, rowBadStart) > strings.Index(after, rowItsRun) {
				t.Error("a run stands before the row of its session")
			}
			recs, err := s.ReadAll()
			if err != nil || len(recs) != 2 || recs[0].SessionID != sidA || recs[0].Events != 7 || recs[1].SessionID != sidC {
				t.Errorf("records = %+v, %v", recs, err)
			}
		})
	}
}

// Here a torn row hides the row after it from the reader, so a rewrite would
// drop a session that nobody saw.
func TestRewriteRefusesDamagedLedger(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	start := time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC)
	for name, rewrite := range ledgerRewrites {
		t.Run(name, func(t *testing.T) {
			s := testStore(t)
			mustOpen(t, s, sidA, start)
			rows := strings.TrimSuffix(ledgerText(t, s), ledgerFooter)
			mustOpen(t, s, sidB, start.Add(time.Minute))
			hidden := strings.TrimPrefix(ledgerText(t, s), rows)
			damaged := rows + `<tr data-session-id="` + sidC + `" data-har` + hidden
			writeLedger(t, s, damaged)
			if err := rewrite(s, start.Add(time.Hour)); err == nil {
				t.Error("want an error")
			}
			if ledgerText(t, s) != damaged {
				t.Error("the rewrite changed the damaged ledger")
			}
		})
	}
}

// A crash during an append leaves an unfinished tag at the end. The next append
// drops it, and so does a rewrite.
func TestRewriteRepairsTornTail(t *testing.T) {
	s := testStore(t)
	start := time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC)
	mustOpen(t, s, sidA, start)
	writeLedger(t, s, strings.TrimSuffix(ledgerText(t, s), ledgerFooter)+rowBadStart+`<tr data-session-i`)
	if err := s.Close(sidA, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if text := ledgerText(t, s); !strings.HasSuffix(text, "</tr>\n"+rowBadStart+ledgerFooter) {
		t.Errorf("ledger = %s", text)
	}
	if rec := mustGet(t, s, sidA); rec.IsOpen() {
		t.Error("the end is missing")
	}
}
