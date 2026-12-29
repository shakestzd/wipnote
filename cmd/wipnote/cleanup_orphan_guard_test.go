package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/observe/otel/indexer"
)

const orphanAge = 15 * 24 * time.Hour

func wantEvents(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "events.ndjson")); err != nil {
		t.Errorf("the events are gone: %v", err)
	}
}

// Without the ledger every session looks like an orphan.
func TestCleanupOrphanRefusesUnreadableLedger(t *testing.T) {
	store := filepath.Join(setupGateTestProject(t), ".wipnote")
	dir := makeOrphanSessionDir(t, store, "recorded", orphanAge)
	if err := os.Mkdir(filepath.Join(store, sessionledger.FileName), 0o755); err != nil {
		t.Fatal(err)
	}
	err := runCleanupOrphanSessions(true, true)
	if err == nil || !strings.Contains(err.Error(), "ledger") {
		t.Errorf("err = %v, want a refusal that names the ledger", err)
	}
	wantEvents(t, dir)
}

// A row can fail to reach the temporary database. The ledger still has it.
func TestCleanupOrphanKeepsLedgerSession(t *testing.T) {
	const sid = "0f8fad5b-d9cb-469f-a165-70867728950e"
	store := filepath.Join(setupGateTestProject(t), ".wipnote")
	dir := makeOrphanSessionDir(t, store, sid, orphanAge)
	if _, err := sessionledger.NewStore(store).Ensure(sessionledger.Record{SessionID: sid, Harness: "claude", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-orphanAge)
	if err := deleteOrphanTelemetry(store, []indexer.OrphanInfo{{SessionID: sid, DirPath: dir, Age: orphanAge, LastWriteAt: old}}); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, dir)
}

func TestCleanupOrphanChecksAgainBeforeDeleting(t *testing.T) {
	store := filepath.Join(setupGateTestProject(t), ".wipnote")
	dir := makeOrphanSessionDir(t, store, "resumed", orphanAge)
	old := time.Now().Add(-orphanAge)
	orphans := []indexer.OrphanInfo{{SessionID: "resumed", DirPath: dir, Age: orphanAge, LastWriteAt: old}}
	if err := os.WriteFile(filepath.Join(dir, "events.ndjson"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := deleteOrphanTelemetry(store, orphans); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, dir)
}

// A folder that cannot be listed can hold a file that is still written.
func TestCleanupOrphanKeepsUnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	store := filepath.Join(setupGateTestProject(t), ".wipnote")
	dir := makeOrphanSessionDir(t, store, "locked", orphanAge)
	if err := os.WriteFile(filepath.Join(dir, "events.ndjson"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := runCleanupOrphanSessions(true, true); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, dir)
}

// The row names its session, although its start time does not parse.
func TestCleanupOrphanKeepsSessionOfMalformedRow(t *testing.T) {
	const sid = "0f8fad5b-d9cb-469f-a165-70867728950e"
	store := filepath.Join(setupGateTestProject(t), ".wipnote")
	dir := makeOrphanSessionDir(t, store, sid, orphanAge)
	ledger := sessionledger.NewStore(store)
	if _, err := ledger.Ensure(sessionledger.Record{SessionID: sid, Harness: "claude", StartedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(ledger.Path())
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(b), `data-start="2026`, `data-start="year`, 1)
	if broken == string(b) {
		t.Fatal("the row has no start to break")
	}
	if err := os.WriteFile(ledger.Path(), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runCleanupOrphanSessions(true, true); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, dir)
}

// A link can replace the folder after the scan. The files behind it belong to
// another session.
func TestCleanupOrphanRefusesLinkedFolder(t *testing.T) {
	store := filepath.Join(setupGateTestProject(t), ".wipnote")
	other := makeOrphanSessionDir(t, store, "other", orphanAge)
	link := filepath.Join(store, "sessions", "orphan")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	orphans := []indexer.OrphanInfo{{SessionID: "orphan", DirPath: link, Age: orphanAge, LastWriteAt: time.Now().Add(-orphanAge)}}
	if err := deleteOrphanTelemetry(store, orphans); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, other)
}
