package db_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/db/dbtest"
)

func TestOtelSignalsCheckConstraints(t *testing.T) {
	dbPath := t.TempDir() + "/otel.db"
	database, err := dbtest.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	database.Exec(
		`INSERT INTO sessions (session_id, agent_assigned) VALUES (?, ?)`,
		"sess-1", "claude-code")

	// kind must be one of metric|log|span.
	_, err = database.Exec(`
		INSERT INTO otel_signals (signal_id, harness, session_id, kind, canonical, native, ts_micros, attrs_json)
		VALUES ('x', 'claude_code', 'sess-1', 'bogus', 'api_request', 'claude_code.api_request', 0, '{}')`)
	if err == nil {
		t.Error("expected CHECK failure for invalid kind, got nil")
	}

	// cost_source must be one of vendor|derived|unknown (or NULL).
	_, err = database.Exec(`
		INSERT INTO otel_signals (signal_id, harness, session_id, kind, canonical, native, ts_micros, cost_source, attrs_json)
		VALUES ('y', 'claude_code', 'sess-1', 'log', 'api_request', 'claude_code.api_request', 0, 'invented', '{}')`)
	if err == nil {
		t.Error("expected CHECK failure for invalid cost_source, got nil")
	}
}
