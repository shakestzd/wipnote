package hooks

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/db/dbtest"
	"github.com/shakestzd/wipnote/core/models"
)

// setupTestDB creates a per-test on-disk SQLite DB with schema and a session.
// Each call gets its own isolated database to prevent UNIQUE constraint
// violations when tests share the same in-memory connection cache.
// Also clears the featureIDCache to prevent cross-test pollution.
func setupTestDB(t *testing.T) *testDB {
	t.Helper()

	// Hooks route derived-index writes to the writer daemon and have no
	// fallback (feat-174dc958). These tests read back what a hook wrote, so a
	// stub daemon applies every routed statement to this database.
	t.Setenv("WIPNOTE_NO_AUTO_WRITER", "1")

	// Reset the global feature ID cache to prevent interference between tests
	// (each test may use the same session ID "test-sess" but with different
	// active features or no active feature).

	dbPath := filepath.Join(t.TempDir(), "wipnote.db")
	t.Setenv("WIPNOTE_DB_PATH", dbPath)
	database, err := dbtest.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	now := time.Now().UTC()

	sess := &models.Session{
		SessionID:     "test-sess",
		AgentAssigned: "claude-code",
		CreatedAt:     now,
		Status:        "active",
		Model:         "sonnet-4",
	}
	if err := dbtest.UpsertSession(database, sess); err != nil {
		t.Fatalf("UpsertSession: %v", err)
	}

	return &testDB{DB: database, now: now, t: t}
}

type testDB struct {
	DB  *sql.DB
	now time.Time
	t   *testing.T
}

func (td *testDB) addFeature(id, ftype, title, status string) {
	td.t.Helper()
	feat := &db.Feature{
		ID:        id,
		Type:      ftype,
		Title:     title,
		Status:    status,
		Priority:  "medium",
		CreatedAt: td.now,
		UpdatedAt: td.now,
	}
	if err := db.UpsertFeature(td.DB, feat); err != nil {
		td.t.Fatalf("UpsertFeature(%s): %v", id, err)
	}
}

func TestBuildActiveItemOneLiner_NotFound(t *testing.T) {
	td := setupTestDB(t)
	defer td.DB.Close()

	hint := buildActiveItemOneLiner("", "nonexistent-id")
	expected := "ACTIVE: nonexistent-id"
	if hint != expected {
		t.Errorf("expected %q, got %q", expected, hint)
	}
}

// TestUserPrompt_PerTurnContextCases pins the per-turn context
// (feat-174dc958): it is exactly the active-item line, built from the
// session's open claim in the canonical claim ledger and the item's canonical
// title. With no claim, or a prompt that is only a system block, there is no
// context at all.
func TestUserPrompt_PerTurnContextCases(t *testing.T) {
	const sid = "aaaa4444-bbbb-cccc-dddd-eeee00006666"
	for _, tc := range []struct {
		name, prompt string
		claim        bool
		want         string
	}{
		{"open claim", "implement the caching layer and search the codebase", true, "ACTIVE: spk-0a0b0c0d — Research caching"},
		{"no claim", "implement the caching layer", false, ""},
		{"system block only", "<system-reminder>internal</system-reminder>", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projectDir := taskClaimProject(t, sid, false)
			writeCanonicalItem(t, projectDir, "spikes", "spk-0a0b0c0d", "spike", "in-progress", "Research caching")
			if tc.claim {
				openCanonicalClaim(t, filepath.Join(projectDir, ".wipnote"), sid, sid, "claude-code", "spk-0a0b0c0d")
			}
			res, err := UserPrompt(&CloudEvent{SessionID: sid, CWD: projectDir, Prompt: tc.prompt})
			if err != nil {
				t.Fatalf("UserPrompt: %v", err)
			}
			if res.AdditionalContext != tc.want {
				t.Errorf("context = %q, want %q", res.AdditionalContext, tc.want)
			}
		})
	}
}
