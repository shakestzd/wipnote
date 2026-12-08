package main

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/internal/limits"
)

// usageNow is the clock; tests replace it.
var usageNow = time.Now

// usageCmd is `wipnote usage`: the account's subscription limits as last
// recorded. It never starts a probe; `usage refresh` does.
func usageCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show subscription limit use, burn rate and projected exhaustion",
		Long: `Shows each limit meter from the snapshots stored in ~/.wipnote/usage: percent
used, reset time, burn per hour and when the meter would reach 100% before it
resets. Percent and reset time are Anthropic's figures. Burn and exhaustion are
wipnote's estimates, from the first snapshot of the current window to the latest,
using its highest percent. They need snapshots at least 30 minutes apart.

This command only reads. Snapshots come from 'wipnote usage refresh' and from
the status line of delegate workers. Claude Code hooks refresh them about every
15 minutes while a session is active. Set usage.refreshMinutes in the wipnote
config to change that, or to 0 to turn it off. Windows that reset more than 14
days ago are dropped.

Claude Code sessions are warned when a limit reaches usage.warnPercent (default
70) or is projected to run out. usage.criticalPercent (default 90) raises the
level. Set usage.warnPercent to 0 to turn the warnings off.`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if format != "text" && format != "json" {
				return fmt.Errorf("unknown --format %q: use text or json", format)
			}
			return printUsage(cmd.OutOrStdout(), format)
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.AddCommand(usageRefreshCmd())
	return cmd
}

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
