package main

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/core/slug"
)

// sessionStaleAfter is how long an active session may be silent before the
// list calls it stale.
const sessionStaleAfter = 24 * time.Hour

// sessionGroups names the alias record field each --group value groups by.
var sessionGroups = map[string]func(sessionalias.Record) string{
	"track":  func(r sessionalias.Record) string { return r.Track },
	"item":   func(r sessionalias.Record) string { return r.WorkItem },
	"family": func(r sessionalias.Record) string { return r.Family },
	"worker": func(r sessionalias.Record) string { return r.Worker },
}

// sessionListCmd lists sessions from the canonical session ledger.
func sessionListCmd() *cobra.Command {
	var activeOnly bool
	var limit int
	var group string

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List sessions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSessionList(cmd.OutOrStdout(), activeOnly, limit, group)
		},
	}
	cmd.Flags().BoolVar(&activeOnly, "active", false, "Only show active sessions")
	cmd.Flags().IntVar(&limit, "limit", 10, "Maximum number of sessions to show")
	cmd.Flags().StringVar(&group, "group", "", "Group by track, item, family or worker")
	return cmd
}

// sessionList is what one listing reads. It writes nothing: it closes no
// session and names none.
type sessionList struct {
	wipnoteDir string
	aliases    map[string]sessionalias.Record
	runStarts  map[string]time.Time // latest run of each session
	aliasWidth int
	now        time.Time
}

func runSessionList(w io.Writer, activeOnly bool, limit int, group string) error {
	key, known := sessionGroups[group]
	if group != "" && !known {
		return fmt.Errorf("unknown --group %q: use track, item, family or worker", group)
	}
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	sessions, err := sessionsFromLedger(dir, activeOnly, limit)
	if err != nil {
		return fmt.Errorf("list sessions: %w", err)
	}
	if len(sessions) == 0 {
		fmt.Fprintln(w, "No sessions found.")
		return nil
	}
	list, err := loadSessionList(dir, sessions)
	if err != nil {
		return err
	}
	list.printHeader(w)
	if group == "" {
		list.printRows(w, sessions)
	} else {
		list.printGroups(w, sessions, group, key)
	}
	fmt.Fprintf(w, "\n%d session(s)\n", len(sessions))
	return nil
}

func loadSessionList(dir string, sessions []*models.Session) (*sessionList, error) {
	aliases, err := sessionalias.NewStore(dir).All()
	if err != nil {
		return nil, fmt.Errorf("read aliases: %w", err)
	}
	records, err := sessionledger.NewStore(dir).ReadAll()
	if err != nil {
		return nil, err
	}
	l := &sessionList{wipnoteDir: dir, aliases: aliases, runStarts: map[string]time.Time{},
		aliasWidth: len("ALIAS"), now: time.Now()}
	for _, r := range records {
		l.runStarts[r.SessionID] = r.LatestRun().StartedAt
	}
	for _, s := range sessions {
		l.aliasWidth = max(l.aliasWidth, lipgloss.Width(aliases[s.SessionID].Alias))
	}
	return l, nil
}

// sessionListRowFormat lays out one `session list` row. CALLS and LAST CALL
// come from the per-session hook data (see sessionActivity) so an
// orchestrator can spot an agent that never made a tool call, or one that
// finished and was never stopped, without inferring it (GH-#179).
const sessionListRowFormat = "%-16s  %s  %-18s  %-10s  %-22s  %-10s  %-6s  %s\n"

// padAlias fills alias to the column width in terminal cells, which fmt cannot
// do: it counts runes, and wide or combining characters are not one cell each.
func (l *sessionList) padAlias(alias string) string {
	return alias + strings.Repeat(" ", max(0, l.aliasWidth-lipgloss.Width(alias)))
}

func (l *sessionList) printHeader(w io.Writer) {
	fmt.Fprintf(w, sessionListRowFormat,
		"SESSION", l.padAlias("ALIAS"), "AGENT", "STATUS", "STARTED", "DURATION", "CALLS", "LAST CALL")
	fmt.Fprintln(w, strings.Repeat("-", 106+l.aliasWidth))
}

func (l *sessionList) printRows(w io.Writer, sessions []*models.Session) {
	for _, s := range sessions {
		l.printRow(w, s, sessionActivityFor(l.wipnoteDir, s.SessionID))
	}
}

func (l *sessionList) printRow(w io.Writer, s *models.Session, act sessionActivity) {
	status, last := s.Status, act.lastCallColumn(l.now)
	if age, evidence, stale := l.staleness(s, act); stale {
		status, last = "stale", fmtDuration(age)+" ago ("+evidence+")"
	}
	fmt.Fprintf(w, sessionListRowFormat,
		slug.Truncate(s.SessionID, 14), l.padAlias(cmp.Or(l.aliases[s.SessionID].Alias, "-")),
		slug.Truncate(s.AgentAssigned, 18), status,
		s.CreatedAt.Local().Format("2006-01-02 15:04:05"), sessionDuration(s), act.callsColumn(), last)
}

// staleness reports an active session with no event for sessionStaleAfter,
// with how old its newest evidence is and what that evidence was. An age below
// zero, from a clock that moved back, is not stale.
func (l *sessionList) staleness(s *models.Session, act sessionActivity) (time.Duration, string, bool) {
	if s.Status != "active" {
		return 0, "", false
	}
	at, evidence := cmp.Or(l.runStarts[s.SessionID], s.CreatedAt), "start"
	if act.Source == "hooks" && act.LastCall.After(at) {
		at, evidence = act.LastCall, "tool call"
	}
	// The activity log hides the signal stream, which may be newer.
	signal := filepath.Join(l.wipnoteDir, "sessions", s.SessionID, "events.ndjson")
	if info, err := os.Stat(signal); err == nil && info.ModTime().After(at) {
		at, evidence = info.ModTime(), "signal"
	}
	age := l.now.Sub(at)
	return age, evidence, age > sessionStaleAfter
}

// printGroups prints each group under a heading, in the order its newest
// session appears, then the sessions that have no value for the field.
func (l *sessionList) printGroups(w io.Writer, sessions []*models.Session, name string,
	key func(sessionalias.Record) string) {
	var order []string
	groups := map[string][]*models.Session{}
	for _, s := range sessions {
		k := key(l.aliases[s.SessionID])
		if _, seen := groups[k]; !seen && k != "" {
			order = append(order, k)
		}
		groups[k] = append(groups[k], s)
	}
	for _, k := range order {
		fmt.Fprintf(w, "\n%s: %s\n", name, k)
		l.printRows(w, groups[k])
	}
	if slices.ContainsFunc(sessions, func(s *models.Session) bool { return key(l.aliases[s.SessionID]) == "" }) {
		fmt.Fprintln(w, "\nungrouped")
		l.printRows(w, groups[""])
	}
}
