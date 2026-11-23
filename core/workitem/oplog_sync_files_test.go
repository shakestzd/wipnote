package workitem

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	testLedgerHeader = "<!DOCTYPE html>\n<html><body>\n<table><tbody>\n"
	testLedgerFooter = "</tbody></table>\n</body></html>\n"
)

func ledgerRow(id, at, note string) string {
	return `<tr id="` + id + `" data-at="` + at + `"><td>` + note + `</td></tr>`
}

func writeLedger(t *testing.T, store, rel string, rows ...string) {
	t.Helper()
	writeStoreFile(t, store, rel, testLedgerHeader+strings.Join(rows, "\n")+"\n"+testLedgerFooter)
}

func writeStoreFile(t *testing.T, store, rel, content string) {
	t.Helper()
	path := filepath.Join(store, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readStoreFile(t *testing.T, store, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(store, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ledgerRows(t *testing.T, store, rel string) []string {
	t.Helper()
	doc := readStoreFile(t, store, rel)
	if !strings.HasPrefix(doc, testLedgerHeader) || !strings.HasSuffix(doc, testLedgerFooter) {
		t.Fatalf("%s lost its header or footer:\n%s", rel, doc)
	}
	_, rows, _, why := splitLedger(doc)
	if why != "" {
		t.Fatalf("%s: %s", rel, why)
	}
	return rows
}

func TestSyncOpLog_LedgersMergeRowByRow(t *testing.T) {
	a, b, folder := syncStores(t)
	rel := "sessions-ledger.html"
	r1 := ledgerRow("s1", "2026-01-01T00:00:00Z", "open")
	writeLedger(t, a, rel, r1)
	mustSync(t, a, folder)
	mustSync(t, b, folder)
	if got := ledgerRows(t, b, rel); len(got) != 1 || got[0] != r1 {
		t.Fatalf("b = %v", got)
	}

	// a closes its row and adds one. b adds another.
	r1closed := ledgerRow("s1", "2026-01-01T00:00:00Z", "closed")
	r2 := ledgerRow("s2", "2026-01-02T00:00:00Z", "from a")
	r3 := ledgerRow("s3", "2026-01-03T00:00:00Z", "from b")
	writeLedger(t, a, rel, r1closed, r2)
	writeLedger(t, b, rel, r1, r3)
	mustSync(t, a, folder)
	mustSync(t, b, folder)
	mustSync(t, a, folder)

	want := []string{r1closed, r2, r3}
	sort.Strings(want)
	for name, store := range map[string]string{"a": a, "b": b} {
		got := ledgerRows(t, store, rel)
		sort.Strings(got)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s rows:\n%s\nwant:\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	if got := ledgerRows(t, b, rel); got[0] != r3 || got[1] != r1closed || got[2] != r2 {
		t.Errorf("b keeps its own rows first, then new rows by time: %v", got)
	}
	if r := mustSync(t, b, folder); r.Received != 0 || r.Sent != 0 || len(r.Updated) != 0 {
		t.Errorf("a sync with nothing new did work: %+v", r)
	}
}

func TestSyncOpLog_WholeFilesTakeTheLaterWrite(t *testing.T) {
	a, b, folder := syncStores(t)
	rel := "plans/plan-aaaa1111.yaml"
	writeStoreFile(t, a, rel, "title: one\n")
	mustSync(t, a, folder)
	mustSync(t, b, folder)
	if got := readStoreFile(t, b, rel); got != "title: one\n" {
		t.Fatalf("b = %q", got)
	}
	// Both edit. b's write is later by the file clock, whoever syncs first.
	writeStoreFile(t, a, rel, "title: from a\n")
	writeStoreFile(t, b, rel, "title: from b\n")
	now := time.Now()
	for store, at := range map[string]time.Time{a: now.Add(time.Minute), b: now.Add(2 * time.Minute)} {
		if err := os.Chtimes(filepath.Join(store, rel), at, at); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, b, folder)
	mustSync(t, a, folder)
	mustSync(t, b, folder)
	for name, store := range map[string]string{"a": a, "b": b} {
		if got := readStoreFile(t, store, rel); got != "title: from b\n" {
			t.Errorf("%s = %q", name, got)
		}
	}
}

func TestSyncOpLog_FileRecordsOutsideTheListAreIgnored(t *testing.T) {
	a, _, folder := syncStores(t)
	writeStoreFile(t, a, "plans/plan-aaaa1111.yaml", "title: one\n")
	mustSync(t, a, folder)
	for _, id := range []string{"file~config.json", "file~..~..~escape.html", "file~plans~sub~x.yaml"} {
		if err := os.MkdirAll(filepath.Join(folder, id), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if r := mustSync(t, a, folder); r.Skipped != 3 || len(r.Updated) != 0 {
		t.Fatalf("sync = %+v", r)
	}
	for _, rel := range []string{"config.json", "plans/sub"} {
		if _, err := os.Stat(filepath.Join(a, rel)); !os.IsNotExist(err) {
			t.Errorf("%s was created (err=%v)", rel, err)
		}
	}
}

func TestSyncOpLog_TornLedgerIsLeftAlone(t *testing.T) {
	a, _, folder := syncStores(t)
	rel := "gate-ledger.html"
	torn := testLedgerHeader + ledgerRow("g1", "2026-01-01T00:00:00Z", "ok") + "\n<tr id=\"g2\" data-at=\"2026"
	writeStoreFile(t, a, rel, torn)
	r := mustSync(t, a, folder)
	if len(r.Rejected) != 1 || r.Sent != 0 {
		t.Fatalf("sync = %+v", r)
	}
	if readStoreFile(t, a, rel) != torn {
		t.Error("the torn ledger was rewritten")
	}
}
