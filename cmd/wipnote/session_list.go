package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/slug"
)

// sessionListCmd lists sessions from the canonical session ledger.
func sessionListCmd() *cobra.Command {
	var activeOnly bool
	var limit int

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List sessions",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runSessionList(activeOnly, limit)
		},
	}
	cmd.Flags().BoolVar(&activeOnly, "active", false, "Only show active sessions")
	cmd.Flags().IntVar(&limit, "limit", 10, "Maximum number of sessions to show")
	return cmd
}

func runSessionList(activeOnly bool, limit int) error {
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}

	sessions, err := sessionsFromLedger(dir, activeOnly, limit)
	if err != nil {
		return fmt.Errorf("list sessions: %w", err)
	}

	if len(sessions) == 0 {
		fmt.Println("No sessions found.")
		return nil
	}

	printSessionListHeader(os.Stdout)
	now := time.Now()
	for _, s := range sessions {
		printSessionRow(os.Stdout, s, sessionActivityFor(dir, s.SessionID), now)
	}
	fmt.Printf("\n%d session(s)\n", len(sessions))
	return nil
}

// sessionListRowFormat lays out one `session list` row. CALLS and LAST CALL
// come from the per-session hook data (see sessionActivity) so an
// orchestrator can spot an agent that never made a tool call, or one that
// finished and was never stopped, without inferring it (GH-#179).
const sessionListRowFormat = "%-16s  %-18s  %-10s  %-22s  %-10s  %-6s  %s\n"

func printSessionListHeader(w io.Writer) {
	fmt.Fprintf(w, sessionListRowFormat,
		"SESSION", "AGENT", "STATUS", "STARTED", "DURATION", "CALLS", "LAST CALL")
	fmt.Fprintln(w, strings.Repeat("-", 104))
}

func printSessionRow(w io.Writer, s *models.Session, act sessionActivity, now time.Time) {
	id := slug.Truncate(s.SessionID, 14)
	agent := slug.Truncate(s.AgentAssigned, 18)
	started := s.CreatedAt.Local().Format("2006-01-02 15:04:05")
	duration := sessionDuration(s)
	fmt.Fprintf(w, sessionListRowFormat,
		id, agent, s.Status, started, duration, act.callsColumn(), act.lastCallColumn(now))
}
