package db_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/db/dbtest"

	"github.com/shakestzd/wipnote/core/db"
)

// openIsolatedDB opens a file-based SQLite in a temp dir so tests
// don't interfere with the shared in-memory database used by other suites.
func openIsolatedDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	database, err := dbtest.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestNormaliseAgentID(t *testing.T) {
	if got := db.NormaliseAgentID(""); got != db.AgentRootSentinel {
		t.Errorf("empty: want %q, got %q", db.AgentRootSentinel, got)
	}
	if got := db.NormaliseAgentID("a1b2"); got != "a1b2" {
		t.Errorf("non-empty: want a1b2, got %q", got)
	}
}
