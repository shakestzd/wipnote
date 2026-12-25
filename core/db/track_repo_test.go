package db_test

import (
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/db"
)

func TestUpsertTrack_Update(t *testing.T) {
	database := openTestDB(t)

	now := time.Now().UTC().Truncate(time.Second)
	track := &db.Track{
		ID:        "trk-test-002",
		Title:     "Original Title",
		Priority:  "medium",
		Status:    "todo",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.UpsertTrack(database, track); err != nil {
		t.Fatalf("first UpsertTrack: %v", err)
	}

	// Update title and status.
	track.Title = "Updated Title"
	track.Status = "in-progress"
	track.UpdatedAt = now.Add(time.Minute)

	if err := db.UpsertTrack(database, track); err != nil {
		t.Fatalf("second UpsertTrack: %v", err)
	}

	var title, status string
	database.QueryRow(
		`SELECT title, status FROM tracks WHERE id = ?`, "trk-test-002",
	).Scan(&title, &status)

	if title != "Updated Title" {
		t.Errorf("title after update: got %q, want %q", title, "Updated Title")
	}
	if status != "in-progress" {
		t.Errorf("status after update: got %q, want %q", status, "in-progress")
	}

	// Exactly one row must exist (upsert, not duplicate insert).
	var count int
	database.QueryRow(`SELECT COUNT(*) FROM tracks WHERE id = ?`, "trk-test-002").Scan(&count)
	if count != 1 {
		t.Errorf("row count: got %d, want 1", count)
	}
}
