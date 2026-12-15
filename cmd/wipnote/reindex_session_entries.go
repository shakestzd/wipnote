package main

import (
	"database/sql"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/models"
)

// activityEntrySelector picks the activity log's entries, and also activity
// entries an older appender put in the usage rollup list once a rollup
// section followed the activity log (bug-75edcb53), so those files are read
// in full. Prompt rollup rows carry no data-event-id or data-tool, so they
// never match the second half.
const activityEntrySelector = "section[data-activity-log] ol li, " +
	"section[data-otel-rollup] ol li[data-event-id][data-tool]"

// upsertActivityEntries upserts each activity entry in article as an event
// and returns how many it wrote. An event ID seen twice is written once.
func upsertActivityEntries(database *sql.DB, article *goquery.Selection, sessionID, agentID string, now time.Time) int {
	seen := map[string]bool{}
	count := 0
	article.Find(activityEntrySelector).Each(func(_ int, li *goquery.Selection) {
		evt := activityEventFromLI(li, sessionID, agentID, now)
		if evt == nil || seen[evt.EventID] {
			return
		}
		seen[evt.EventID] = true
		if err := dbpkg.UpsertEvent(database, evt); err != nil {
			return // skip on upsert failure
		}
		count++
	})
	return count
}

// activityEventFromLI turns one activity <li> into an event, or nil for an
// entry to skip.
func activityEventFromLI(li *goquery.Selection, sessionID, agentID string, now time.Time) *models.AgentEvent {
	eventID := attrOrDefault(li, "data-event-id", "")
	if eventID == "" {
		return nil // skip entries without an event ID
	}

	toolName := attrOrDefault(li, "data-tool", "")
	status := "completed"
	if attrOrDefault(li, "data-success", "true") == "false" {
		status = "failed"
	}
	// An explicit data-status attribute on the <li> (e.g. "aborted" from
	// the orphan sweep) takes precedence over the success→status mapping
	// so round-trip reindex rebuilds aborted events as aborted.
	if explicit := attrOrDefault(li, "data-status", ""); explicit != "" {
		status = explicit
	}

	summary := strings.TrimSpace(li.Text())
	if len([]rune(summary)) > maxInputSummaryLen {
		summary = string([]rune(summary)[:maxInputSummaryLen-1]) + "\u2026"
	}
	if toolName == "UserQuery" && ingest.IsSystemMessage(summary) {
		return nil
	}

	return &models.AgentEvent{
		EventID:       eventID,
		AgentID:       agentID,
		EventType:     models.EventToolCall,
		Timestamp:     parseSessionTimestamp(attrOrDefault(li, "data-ts", "")),
		ToolName:      toolName,
		InputSummary:  summary,
		SessionID:     sessionID,
		FeatureID:     attrOrDefault(li, "data-feature", ""),
		ParentEventID: attrOrDefault(li, "data-parent", ""),
		Status:        status,
		Source:        "reindex",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}
