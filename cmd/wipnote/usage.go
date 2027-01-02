package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/limits"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type usageOpts struct {
	days        int
	item        string
	actions     bool
	jsonOut     bool
	thisProject bool
	top         int
	root        string
}

func usageCmd() *cobra.Command {
	var o usageOpts
	var format string
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show Claude Code session costs and subscription limits",
		Long: `Read Claude Code transcripts and report usage in API-price-weighted units:
share by token type, top sessions (peak context, span, idle cache rebuilds),
top work items, calls per session, the biggest tool outputs, and what the
fresh start at the context threshold saves. docs/design/fresh-start.md defines
those figures.

With no flags, also show the latest subscription limits. Use --format text
or --format json for limits alone. Run 'wipnote usage refresh' to update them.
Burn and exhaustion estimates need snapshots at least 30 minutes apart.

  --item ID   usage attributed to one work item (from the status line's
              per-session record in .wipnote/usage/sessions/)
  --actions   what wipnote did: outputs clipped, characters saved, handoffs`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := cmd.OutOrStdout()
			filter := usageTranscriptFlag(cmd)
			if cmd.Flags().Changed("format") {
				if filter != "" {
					return fmt.Errorf("--format cannot be combined with --%s", filter)
				}
				if format != "text" && format != "json" {
					return fmt.Errorf("unknown --format %q: use text or json", format)
				}
				return printUsage(w, format)
			}
			if err := runUsage(w, o); err != nil || filter != "" {
				return err
			}
			return printUsage(w, "text")
		},
	}
	cmd.Flags().IntVar(&o.days, "days", usage.WindowDays, "Look back this many days")
	cmd.Flags().StringVar(&o.item, "item", "", "Show usage attributed to this work item")
	cmd.Flags().BoolVar(&o.actions, "actions", false, "List what wipnote did to keep context small")
	cmd.Flags().BoolVar(&o.jsonOut, "json", false, "Output JSON")
	cmd.Flags().BoolVar(&o.thisProject, "this-project", false, "Only this project's transcripts")
	cmd.Flags().IntVar(&o.top, "top", 10, "How many sessions and outputs to list")
	cmd.Flags().StringVar(&o.root, "transcripts", "", "Transcript folder (default ~/.claude/projects)")
	cmd.Flags().StringVar(&format, "format", "text", "Show only subscription limits in text or json")
	cmd.AddCommand(usageKeepCmd(), usageSwitchCmd(), usageColdCmd(), usageDraftCmd(), usageRefreshCmd(), usageRecordCmd())
	return cmd
}

// usageTranscriptFlag excludes inherited flags such as --project-dir.
func usageTranscriptFlag(cmd *cobra.Command) string {
	var filter string
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if f.Changed && f.Name != "format" {
			filter = f.Name
		}
	})
	return filter
}

func runUsage(w io.Writer, o usageOpts) error {
	now := usageNow()
	since := now.Add(-time.Duration(o.days) * 24 * time.Hour)
	store, _ := findExistingWipnoteDir()
	switch {
	case o.item != "":
		return printItemUsage(w, store, o.item, o.jsonOut)
	case o.actions:
		return printActions(w, store, since, o.jsonOut)
	}
	opts := usage.ScanOptions{Root: o.root, Since: since}
	if opts.Root == "" {
		opts.Root = usage.DefaultProjectsRoot()
	}
	if o.thisProject && store != "" {
		// Transcripts are filed under the checkout, not an app-owned store's owner.
		opts.Project = usage.ProjectFolderName(paths.CodeRoot(filepath.Dir(store)))
	}
	agg, err := usage.Scan(opts)
	if err != nil {
		return err
	}
	rep := agg.Report(since, o.top)
	log := usage.ReadFreshLog(store)
	fresh := agg.FreshStart(log, since, now)
	rep.FreshStart, rep.Unreadable = &fresh, append(rep.Unreadable, log.Unreadable...)
	items := topItems(store, o.top)
	if o.jsonOut {
		return json.NewEncoder(w).Encode(struct {
			usage.Report
			Items []itemUnits `json:"top_work_items"`
		}{rep, items})
	}
	printUsageReport(w, rep, items, o.days)
	return nil
}

type itemUnits struct {
	Item     string  `json:"item"`
	Units    float64 `json:"units"`
	Sessions int     `json:"sessions"`
}

// topItems ranks work items by the units the status line attributed to them.
func topItems(store string, n int) []itemUnits {
	if store == "" {
		return nil
	}
	by := map[string]*itemUnits{}
	for _, s := range usage.LoadAllSessions(store) {
		for id, u := range s.ByItem {
			it, ok := by[id]
			if !ok {
				it = &itemUnits{Item: id}
				by[id] = it
			}
			it.Units += u
			it.Sessions++
		}
	}
	out := make([]itemUnits, 0, len(by))
	for _, it := range by {
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Units > out[j].Units })
	return out[:min(n, len(out))]
}

func printUsageReport(w io.Writer, r usage.Report, items []itemUnits, days int) {
	fmt.Fprintf(w, "Claude Code usage, last %d days: %s units in %d calls across %d sessions\n", days, usage.HumanTokens(r.TotalUnits), r.Calls, r.Sessions)
	fmt.Fprintf(w, "%s\n\n", r.Weights)
	fmt.Fprintln(w, "Share by token type")
	t := r.ByType
	for _, row := range []struct {
		name string
		v    float64
	}{{"cache read", t.CacheRead}, {"cache write 1h", t.Cache1h}, {"cache write 5m", t.Cache5m}, {"output", t.Output}, {"input", t.Input}} {
		fmt.Fprintf(w, "  %-15s %5.1f%%  %s\n", row.name, pct(row.v, r.TotalUnits), bar(row.v, r.TotalUnits))
	}
	fmt.Fprintf(w, "\nContext per call: median %s, p90 %s · calls per session (median): %d\n",
		usage.HumanTokens(float64(r.MedianContext)), usage.HumanTokens(float64(r.P90Context)), r.MedianCalls)
	fmt.Fprintf(w, "Top 10 sessions: %.0f%% · sessions spanning >1 day: %.0f%% · subagents: %.0f%%\n",
		r.Top10Share*100, r.MultiDayShare*100, r.SubagentShare*100)
	fmt.Fprintf(w, "Idle cache rebuilds: %d (%.1f%% of usage) · cache writes at 1-hour TTL: %.0f%%\n\n",
		r.IdleRebuilds, r.IdleRebuildShare*100, r.OneHourShare*100)
	printFreshStart(w, r.FreshStart, days)
	printTopSessions(w, r.TopSessions)
	printItems(w, items)
	printTools(w, r)
	printUnreadable(w, r.Unreadable)
}

func printTopSessions(w io.Writer, rows []usage.SessionRow) {
	fmt.Fprintln(w, "Top sessions")
	fmt.Fprintf(w, "  %-10s %8s %6s %8s %9s %6s %8s\n", "session", "units", "share", "peak", "span", "calls", "rebuilds")
	for _, s := range rows {
		fmt.Fprintf(w, "  %-10s %8s %5.1f%% %8s %9s %6d %8d\n", shortID(s.ID), usage.HumanTokens(s.Units), s.Share*100,
			usage.HumanTokens(float64(s.PeakContext)), humanSpan(s.Span), s.Calls, s.IdleRebuilds)
	}
	fmt.Fprintln(w)
}

func printItems(w io.Writer, items []itemUnits) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, "Top work items (attributed by the status line while each was active)")
	for _, it := range items {
		fmt.Fprintf(w, "  %-16s %8s  %d session(s)\n", it.Item, usage.HumanTokens(it.Units), it.Sessions)
	}
	fmt.Fprintln(w)
}

func printTools(w io.Writer, r usage.Report) {
	fmt.Fprintln(w, "Tool output entering context, by tool (characters)")
	for i, t := range r.Tools {
		if i == 8 {
			break
		}
		fmt.Fprintf(w, "  %-28s %5.1f%%  %8s chars in %d results\n", clipName(t.Tool, 28), t.Share*100, usage.HumanTokens(float64(t.Chars)), t.Count)
	}
	printImages(w, r.Images)
	fmt.Fprintln(w, "\nBiggest single tool outputs")
	for _, b := range r.Biggest {
		fmt.Fprintf(w, "  %8s chars  %-28s %s  %s\n", usage.HumanTokens(float64(b.Chars)), clipName(b.Tool, 28), shortID(b.Session), b.Time.Local().Format("2006-01-02 15:04"))
	}
}

func printItemUsage(w io.Writer, store, item string, jsonOut bool) error {
	if store == "" {
		return fmt.Errorf("no wipnote store here: per-item usage lives in .wipnote/usage/sessions/")
	}
	type row struct {
		Session string  `json:"session"`
		Units   float64 `json:"units"`
	}
	var rows []row
	var total float64
	for _, s := range usage.LoadAllSessions(store) {
		if u := s.ByItem[item]; u > 0 {
			rows = append(rows, row{s.SessionID, u})
			total += u
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Units > rows[j].Units })
	if jsonOut {
		return json.NewEncoder(w).Encode(map[string]any{"item": item, "units": total, "sessions": rows, "weights": usage.WeightsSummary})
	}
	fmt.Fprintf(w, "%s: %s units across %d session(s) (API-price-weighted)\n", item, usage.HumanTokens(total), len(rows))
	for _, r := range rows {
		fmt.Fprintf(w, "  %-10s %8s\n", shortID(r.Session), usage.HumanTokens(r.Units))
	}
	if len(rows) == 0 {
		fmt.Fprintln(w, "  No usage recorded. Attribution comes from the status line (`wipnote statusline`) while the item is active.")
	}
	return nil
}

func printActions(w io.Writer, store string, since time.Time, jsonOut bool) error {
	acts := usage.ReadActions(store, since)
	by := map[string]*actionSum{}
	subjects := map[string]map[string]int{}
	for _, a := range acts {
		s, ok := by[a.Kind]
		if !ok {
			s = &actionSum{}
			by[a.Kind] = s
			subjects[a.Kind] = map[string]int{}
		}
		s.Count++
		s.Saved += a.SavedChars
		subjects[a.Kind][a.Subject]++
	}
	if jsonOut {
		return json.NewEncoder(w).Encode(map[string]any{"since": since, "by_kind": by, "subjects": subjects})
	}
	fmt.Fprintf(w, "What wipnote did since %s\n", since.Local().Format("2006-01-02"))
	clip, pass := by[usage.ActionClip], by[usage.ActionClipPass]
	if clip != nil || pass != nil {
		c, p := countOf(clip), countOf(pass)
		fmt.Fprintf(w, "  Bash: wrapped %d commands, clipped %d outputs, saved %s chars\n", c+p, c, usage.HumanTokens(float64(savedOf(clip))))
		fmt.Fprintf(w, "    clipped by prefix: %s\n", topSubjects(subjects[usage.ActionClip]))
		fmt.Fprintf(w, "    passed through:    %s\n", topSubjects(subjects[usage.ActionClipPass]))
	}
	for _, k := range []string{usage.ActionReadLimit, usage.ActionMCPClip, usage.ActionMCPAdvice, usage.ActionHandoff, usage.ActionColdResume, usage.ActionColdBlock, usage.ActionDelegate} {
		if s := by[k]; s != nil {
			fmt.Fprintf(w, "  %-14s %d", k, s.Count)
			if s.Saved > 0 {
				fmt.Fprintf(w, ", saved %s chars", usage.HumanTokens(float64(s.Saved)))
			}
			fmt.Fprintln(w)
		}
	}
	if len(acts) == 0 {
		fmt.Fprintln(w, "  Nothing yet.")
	}
	return nil
}

// usageNow is the clock; tests replace it.
var usageNow = time.Now

func printUsage(w io.Writer, format string) error {
	history, err := limits.DefaultStore().History()
	if err != nil {
		return fmt.Errorf("read limit history: %w", err)
	}
	report := limits.BuildReport(history, usageNow())
	if format == "json" {
		return json.NewEncoder(w).Encode(report)
	}
	if len(report.Meters) == 0 {
		_, err = fmt.Fprintln(w, "No current limit snapshots. Run 'wipnote usage refresh'.")
		return err
	}
	for _, m := range report.Meters {
		if _, err := fmt.Fprintln(w, meterLine(m)); err != nil {
			return err
		}
	}
	return nil
}

// meterLine is one meter's text line, each figure labelled official or estimate.
func meterLine(m limits.Meter) string {
	const layout = "2006-01-02 15:04Z"
	name := m.Provider + " " + m.Kind
	if m.Scope != "" {
		name += " " + m.Scope
	}
	burn, end := "burn unknown", "exhaustion unknown"
	if m.BurnPerHour != nil {
		burn = fmt.Sprintf("burn %.2f%%/h (estimate)", *m.BurnPerHour)
		end = "no exhaustion projected (estimate)"
	}
	if m.ProjectedExhaustion != nil {
		end = "exhaustion " + m.ProjectedExhaustion.UTC().Format(layout) + " (estimate)"
	}
	return fmt.Sprintf("%s: %g%% (%s), resets %s (%s), %s, %s", name, m.Percent, m.Provenance,
		m.ResetsAt.UTC().Format(layout), m.Provenance, burn, end)
}
