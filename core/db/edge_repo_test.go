package db_test

import (
	"database/sql"
	"testing"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/db/dbtest"
)

// openTestDB creates an in-memory SQLite database with the full wipnote schema.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := dbtest.Open(":memory:")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestInsertEdge_Idempotent(t *testing.T) {
	database := openTestDB(t)

	args := []any{
		"feat-a-blocked_by-feat-b", "feat-a", "feature", "feat-b", "feature",
		"blocked_by", map[string]string{"reason": "waiting"},
	}
	insert := func() {
		err := db.InsertEdge(
			database,
			args[0].(string), args[1].(string), args[2].(string),
			args[3].(string), args[4].(string), args[5].(string),
			args[6].(map[string]string),
		)
		if err != nil {
			t.Fatalf("InsertEdge: %v", err)
		}
	}

	insert()
	insert() // second call must not error (INSERT OR REPLACE)

	var count int
	database.QueryRow(`SELECT COUNT(*) FROM graph_edges`).Scan(&count)
	if count != 1 {
		t.Errorf("expected exactly 1 row after two identical inserts, got %d", count)
	}
}

func TestInsertEdge_WithMetadata(t *testing.T) {
	database := openTestDB(t)

	metadata := map[string]string{"since": "2026-01-01", "source": "test"}
	err := db.InsertEdge(
		database,
		"spk-x-part_of-trk-y", "spk-x", "spike", "trk-y", "track",
		"part_of", metadata,
	)
	if err != nil {
		t.Fatalf("InsertEdge with metadata: %v", err)
	}

	var metaJSON string
	database.QueryRow(`SELECT metadata FROM graph_edges WHERE edge_id = ?`,
		"spk-x-part_of-trk-y").Scan(&metaJSON)
	if metaJSON == "" {
		t.Error("expected metadata JSON to be stored, got empty string")
	}
}
