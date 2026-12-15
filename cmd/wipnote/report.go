// Register in main.go: rootCmd.AddCommand(reportCmd())
package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/slug"
	"github.com/spf13/cobra"
)

func reportCmd() *cobra.Command {
	var summaryOnly bool
	var toolArgs string
	var snapDir string
	var snapWindows []int

	cmd := &cobra.Command{
		Use:   "report [session-id]",
		Short: "What Did Claude Do? — timeline of a session's activity",
		Long: `Display a timeline of tool calls and delegations for a session.

If no session-id is given, the most recent session is used.

Example:
  wipnote report
  wipnote report sess-abc123
  wipnote report --summary

If the argument names a read-only MCP tool (overview, sessions, session_trace,
work_items, cost), the tool runs in-process and its structured JSON is printed
to stdout instead (see mcp_report.go):
  wipnote report cost --args '{"group_by":"model"}'

"report snapshot" writes the documents the wipnote Overview artifact reads (one
per view and time window, plus batch.json) so a Claude session can upload them to
the artifact's database in one call:
  wipnote report snapshot --dir /tmp/wipnote-snapshot --windows 24,168,720`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && args[0] == reportSnapshotArg {
				if snapDir == "" {
					snapDir = filepath.Join(os.TempDir(), "wipnote-snapshot")
				}
				return runReportSnapshot(cmd.OutOrStdout(), snapDir, snapWindows)
			}
			if len(args) == 1 && isMCPToolName(args[0]) {
				return runReportTool(cmd.OutOrStdout(), args[0], toolArgs)
			}
			sessionID := ""
			if len(args) > 0 {
				sessionID = args[0]
			}
			return runReport(sessionID, summaryOnly)
		},
	}
	cmd.Flags().BoolVar(&summaryOnly, "summary", false, "Print only summary stats (no timeline)")
	cmd.Flags().StringVar(&toolArgs, "args", "", "JSON object of arguments when running an MCP tool")
	cmd.Flags().StringVar(&snapDir, "dir", "", "Output directory for 'report snapshot' (default: a wipnote-snapshot folder in the temp dir)")
	cmd.Flags().IntSliceVar(&snapWindows, "windows", []int{24, 168, 720}, "Time windows in hours for 'report snapshot'")
	return cmd
}

// runReport orchestrates session lookup, event fetch, and display.
func runReport(sessionID string, summaryOnly bool) error {
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return err
	}

	database, err := openDB(dir)
	if err != nil {
		return err
	}
	defer database.Close()

	if sessionID == "" {
		sessionID, err = dbpkg.MostRecentSession(database)
		if err != nil {
			return fmt.Errorf("find most recent session: %w", err)
		}
		if sessionID == "" {
			return fmt.Errorf("no sessions found in the database\nRun 'wipnote ingest' to import Claude Code session transcripts, or 'wipnote session start' to begin tracking.")
		}
	}

	if err := loadSessionActivity(database, dir, sessionID); err != nil {
		return fmt.Errorf("load session activity: %w", err)
	}

	session, err := dbpkg.GetSession(database, sessionID)
	if err != nil {
		return fmt.Errorf("load session: %w", err)
	}

	events, err := dbpkg.ListEventsBySessionAsc(database, sessionID, 0)
	if err != nil {
		return fmt.Errorf("load events: %w", err)
	}

	if summaryOnly {
		printReportSummary(session, events)
		return nil
	}

	printReportHeader(session)
	printTimeline(events)
	printReportSummary(session, events)
	return nil
}

// loadSessionActivity reads one session's activity log into the projection.
// The projection openDB builds holds no tool calls, because reading every
// session's log on each command is too slow. Without this step the report
// showed zero tool calls for every session (bug-7687a957). A session with no
// activity file is left as it is.
func loadSessionActivity(database *sql.DB, wipnoteDir, sessionID string) error {
	path := filepath.Join(wipnoteDir, "sessions", sessionID+".html")
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	_, err := parseSessionHTML(database, path, filepath.Dir(wipnoteDir))
	return err
}

// printReportHeader prints the session header block.
func printReportHeader(s *models.Session) {
	start := s.CreatedAt.Local().Format("2006-01-02 15:04")
	end := "active"
	dur := "ongoing"

	if s.CompletedAt != nil {
		end = s.CompletedAt.Local().Format("15:04")
		dur = fmtDuration(s.CompletedAt.Sub(s.CreatedAt))
	}

	fmt.Printf("Session: %s  (%s — %s, %s)\n", s.SessionID, start, end, dur)
	if s.ActiveFeatureID != "" {
		fmt.Printf("Feature: %s\n", s.ActiveFeatureID)
	}
	if s.AgentAssigned != "" {
		fmt.Printf("Agent:   %s\n", s.AgentAssigned)
	}
	fmt.Println()
}

// printTimeline displays the hierarchical event timeline.
func printTimeline(events []models.AgentEvent) {
	childrenOf := buildChildIndex(events)
	printed := make(map[string]bool)

	for _, e := range events {
		if e.ParentEventID != "" {
			continue // printed recursively as a child
		}
		printEventRow(e, 0, childrenOf, printed)
	}
	fmt.Println()
}

// buildChildIndex maps parent_event_id → slice of child events.
func buildChildIndex(events []models.AgentEvent) map[string][]models.AgentEvent {
	m := make(map[string][]models.AgentEvent, len(events))
	for _, e := range events {
		if e.ParentEventID != "" {
			m[e.ParentEventID] = append(m[e.ParentEventID], e)
		}
	}
	return m
}

// printEventRow prints one event at the given indent depth, then recurses into children.
func printEventRow(
	e models.AgentEvent,
	depth int,
	childrenOf map[string][]models.AgentEvent,
	printed map[string]bool,
) {
	if printed[e.EventID] {
		return
	}
	printed[e.EventID] = true

	indent := strings.Repeat("  ", depth)
	ts := e.Timestamp.Local().Format("15:04")
	label := eventLabel(e)
	extra := eventExtra(e)

	if extra != "" {
		fmt.Printf("%s%s  %-16s  %s\n", indent, ts, label, extra)
	} else {
		fmt.Printf("%s%s  %s\n", indent, ts, label)
	}

	for _, child := range childrenOf[e.EventID] {
		printEventRow(child, depth+1, childrenOf, printed)
	}
}

// eventLabel returns the display label for an event (tool name or type).
func eventLabel(e models.AgentEvent) string {
	if e.ToolName != "" {
		return e.ToolName
	}
	return string(e.EventType)
}

// reportSummaryWidth is the most runes of a call's summary a report row shows.
const reportSummaryWidth = 80

// eventExtra returns what a row shows after the label: the call's summary,
// then the subagent it started or the work item it ran under.
func eventExtra(e models.AgentEvent) string {
	var parts []string
	if summary := eventSummary(e); summary != "" {
		parts = append(parts, summary)
	}
	switch {
	case e.SubagentType != "":
		parts = append(parts, fmt.Sprintf("→ %s", e.SubagentType))
	case e.FeatureID != "":
		parts = append(parts, fmt.Sprintf("[%s]", e.FeatureID))
	}
	return strings.Join(parts, "  ")
}

// eventSummary returns the call's input summary as one short line, so two
// calls of one tool can be told apart. A summary that only repeats the tool
// name adds nothing to the row and is left out.
func eventSummary(e models.AgentEvent) string {
	summary := strings.Join(strings.Fields(e.InputSummary), " ")
	if summary == e.ToolName {
		return ""
	}
	return slug.Truncate(summary, reportSummaryWidth)
}

// printReportSummary prints the summary stats footer.
func printReportSummary(s *models.Session, events []models.AgentEvent) {
	stats := tallyReportStats(events)
	fmt.Printf("Summary: %d tool calls", stats.toolCalls)
	if stats.delegations > 0 {
		fmt.Printf(", %d delegation(s)", stats.delegations)
	}
	if stats.directEdits > 0 {
		fmt.Printf(", %d direct edit(s)", stats.directEdits)
	}
	if stats.elapsed > 0 {
		fmt.Printf(", session duration %s", fmtDuration(stats.elapsed))
	}
	fmt.Println()
	_ = s // session available for future enrichment
}

// reportStats holds aggregated stats for the summary line.
type reportStats struct {
	toolCalls   int
	delegations int
	directEdits int
	elapsed     time.Duration
}

// tallyReportStats counts tool calls, delegations, and direct edits.
func tallyReportStats(events []models.AgentEvent) reportStats {
	var s reportStats
	for _, e := range events {
		switch {
		case e.ToolName == "Task" || e.SubagentType != "":
			s.delegations++
			s.toolCalls++
		case e.ToolName == "Edit" || e.ToolName == "Write":
			s.directEdits++
			s.toolCalls++
		case e.ToolName != "":
			s.toolCalls++
		}
	}
	if len(events) >= 2 {
		first := events[0].Timestamp
		last := events[len(events)-1].Timestamp
		if last.After(first) {
			s.elapsed = last.Sub(first)
		}
	}
	return s
}
