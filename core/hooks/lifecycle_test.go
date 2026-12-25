package hooks

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/db/dbtest"
)

// setupLifecycleDB creates a temp project dir with .wipnote/ and a real
// SQLite DB. Returns the database and the project dir.
func setupLifecycleDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	// Hooks have no daemon-miss fallback (feat-174dc958); a stub daemon
	// applies every routed statement to the database opened below.
	t.Setenv("WIPNOTE_NO_AUTO_WRITER", "1")
	projectDir := t.TempDir()
	hgDir := filepath.Join(projectDir, ".wipnote")
	if err := os.MkdirAll(hgDir, 0o755); err != nil {
		t.Fatalf("mkdir .wipnote: %v", err)
	}
	dbPath := filepath.Join(hgDir, "wipnote.db")
	// Pin WIPNOTE_DB_PATH so SessionStart's daemon-routed writes (which fall back
	// to a direct write at DBPath(projectRoot) when no daemon is running) land in
	// the same file this handle reads back from. See openWipnoteTestDB.
	t.Setenv("WIPNOTE_DB_PATH", dbPath)
	database, err := dbtest.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database, projectDir
}
