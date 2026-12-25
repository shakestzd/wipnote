package main

import (
	"bytes"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/db/dbtest"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

// ---------- shared helpers ----------

// setupWipnoteDirWithDB creates a .wipnote/ directory tree with an SQLite DB
// at the given root, and returns the wipnoteDir path.
func setupWipnoteDirWithDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	root := t.TempDir()
	wipnoteDir := filepath.Join(root, ".wipnote")
	sessionsDir := filepath.Join(wipnoteDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(wipnoteDir, "features"), 0o755); err != nil { // a store marker
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(wipnoteDir, ".db"), 0o755); err != nil {
		t.Fatalf("mkdir .db: %v", err)
	}
	dbPath := filepath.Join(wipnoteDir, ".db", "wipnote.db")
	t.Setenv("WIPNOTE_DB_PATH", dbPath)
	database, err := dbtest.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return wipnoteDir, database
}

// captureStdout captures os.Stdout during fn() and returns what was printed.
// Used across the package, not just here.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("copy: %v", err)
	}
	return buf.String()
}

// ---------- ghost-sessions removal ----------

// ---------- helpers ----------

// ---------- orphan-sessions tests ----------

// makeOrphanSessionDir creates a session directory under wipnoteDir/sessions/<id>/
// with an events.ndjson file and optionally back-dates it.
func makeOrphanSessionDir(t *testing.T, wipnoteDir, sessionID string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(wipnoteDir, "sessions", sessionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", dir, err)
	}
	ndjson := filepath.Join(dir, "events.ndjson")
	if err := os.WriteFile(ndjson, []byte{}, 0o644); err != nil {
		t.Fatalf("WriteFile events.ndjson: %v", err)
	}
	if age > 0 {
		oldTime := time.Now().Add(-age)
		_ = os.Chtimes(dir, oldTime, oldTime)
		_ = os.Chtimes(ndjson, oldTime, oldTime)
	}
	return dir
}

// TestRunCleanupOrphanSessions_ListDoesNotDelete verifies that --list (no
// --delete) prints candidates but does not remove any directories.
func TestRunCleanupOrphanSessions_ListDoesNotDelete(t *testing.T) {
	wipnoteDir, database := setupWipnoteDirWithDB(t)
	// Create an orphan session directory (no DB row).
	orphanDir := makeOrphanSessionDir(t, wipnoteDir, "orphan-list-cli-01", 20*24*time.Hour)
	database.Close()

	origFlag := projectDirFlag
	projectDirFlag = filepath.Dir(wipnoteDir)
	defer func() { projectDirFlag = origFlag }()

	output := captureStdout(t, func() {
		err := runCleanupOrphanSessions(false /* delete */, false /* yes */)
		if err != nil {
			t.Errorf("runCleanupOrphanSessions list: %v", err)
		}
	})

	// Directory must still exist (dry-run / list).
	if _, err := os.Stat(orphanDir); err != nil {
		t.Errorf("orphan dir should still exist after list: %v", err)
	}

	// Output should mention the orphan or a summary line.
	if len(output) == 0 {
		t.Error("expected non-empty output from orphan-sessions list")
	}
}

// TestRunCleanupOrphanSessions_DeleteRequiresYes verifies --delete without
// --yes returns an error.
func TestRunCleanupOrphanSessions_DeleteRequiresYes(t *testing.T) {
	wipnoteDir, database := setupWipnoteDirWithDB(t)
	makeOrphanSessionDir(t, wipnoteDir, "orphan-noyes-01", 20*24*time.Hour)
	database.Close()

	origFlag := projectDirFlag
	projectDirFlag = filepath.Dir(wipnoteDir)
	defer func() { projectDirFlag = origFlag }()

	err := runCleanupOrphanSessions(true /* delete */, false /* yes */)
	if err == nil {
		t.Error("expected error when --delete is used without --yes")
	}
}

// TestRunCleanupOrphanSessions_DeleteWithYesRemovesEligible verifies that
// --delete --yes removes orphan directories older than OrphanRetentionDays.
func TestRunCleanupOrphanSessions_DeleteWithYesRemovesEligible(t *testing.T) {
	wipnoteDir, database := setupWipnoteDirWithDB(t)

	// Old orphan (20 days > 14-day retention, no recent writes after chtimes).
	oldOrphanDir := makeOrphanSessionDir(t, wipnoteDir, "old-orphan-del-01", 20*24*time.Hour)
	// Young orphan (5 days < 14-day retention) — must NOT be deleted.
	youngOrphanDir := makeOrphanSessionDir(t, wipnoteDir, "young-orphan-del-01", 5*24*time.Hour)

	database.Close()

	origFlag := projectDirFlag
	projectDirFlag = filepath.Dir(wipnoteDir)
	defer func() { projectDirFlag = origFlag }()

	err := runCleanupOrphanSessions(true /* delete */, true /* yes */)
	if err != nil {
		t.Fatalf("runCleanupOrphanSessions delete: %v", err)
	}

	// Old orphan must be gone.
	if _, err := os.Stat(oldOrphanDir); !os.IsNotExist(err) {
		t.Errorf("old orphan dir should be deleted, got stat err: %v", err)
	}

	// Young orphan must remain.
	if _, err := os.Stat(youngOrphanDir); err != nil {
		t.Errorf("young orphan dir should still exist: %v", err)
	}
}

// TestRunCleanupOrphanSessions_NoOrphans verifies clean output when there
// are no orphan directories.
func TestRunCleanupOrphanSessions_NoOrphans(t *testing.T) {
	wipnoteDir, database := setupWipnoteDirWithDB(t)
	database.Close()

	// A session is "known" when the CANONICAL session ledger says so. This
	// used to INSERT straight into a file-backed sessions table; the command
	// now reads a projection hydrated from the ledger, so seeding the table
	// directly seeded a database nothing opens and the known session read as
	// an orphan (feat-fc3cc9e0).
	seedSessionLedgerEntry(t, wipnoteDir, "3f6b1c2e-8a44-4d9b-9f21-77c0de5a1b34")
	makeOrphanSessionDir(t, wipnoteDir, "3f6b1c2e-8a44-4d9b-9f21-77c0de5a1b34", 0)

	origFlag := projectDirFlag
	projectDirFlag = filepath.Dir(wipnoteDir)
	defer func() { projectDirFlag = origFlag }()

	output := captureStdout(t, func() {
		err := runCleanupOrphanSessions(false /* delete */, false /* yes */)
		if err != nil {
			t.Errorf("runCleanupOrphanSessions no-orphans: %v", err)
		}
	})

	if !strings.Contains(output, "No orphan") {
		t.Errorf("expected 'No orphan' message, got: %q", output)
	}
}

// seedSessionLedgerEntry writes one open session into the canonical session
// ledger, which is what hydrates the projection's `sessions` table.
func seedSessionLedgerEntry(t *testing.T, wipnoteDir, sessionID string) {
	t.Helper()
	if _, err := sessionledger.NewStore(wipnoteDir).Open(sessionledger.Record{
		SessionID: sessionID,
		Harness:   "claude-code",
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed session ledger %s: %v", sessionID, err)
	}
}
