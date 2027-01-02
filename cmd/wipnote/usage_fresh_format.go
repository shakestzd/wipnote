package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
)

// The fresh-start section of `wipnote usage`. core/usage computes and defines
// every figure; this file only words them.

const reportDate = "2006-01-02"

func printFreshStart(w io.Writer, r *usage.FreshReport, days int) {
	if r == nil {
		return
	}
	fmt.Fprintf(w, "Fresh start at the context threshold, last %d days\n", days)
	fmt.Fprintln(w, "  Threshold events by outcome: "+outcomesText(r))
	fmt.Fprintln(w, "  Pick-up rate of ready handoffs: "+pickUpText(r))
	fmt.Fprintf(w, "  Units per call, %d days before and after %s: %s\n", usage.CompareDays, r.Cost.Switched.Format(reportDate), switchCostText(r.Cost))
	fmt.Fprintln(w, "  First-call cost of fresh sessions, median: "+firstCallText(r))
	fmt.Fprintf(w, "  Reads in the first %d calls of a fresh session: %s\n", r.ReadCalls, readsText(r.Reads))
	if r.NoTranscript > 0 {
		fmt.Fprintf(w, "  %d fresh session(s) have no transcript in this report\n", r.NoTranscript)
	}
	fmt.Fprintln(w)
}

func outcomesText(r *usage.FreshReport) string {
	if r.Events == 0 {
		return "none recorded"
	}
	parts := make([]string, len(r.Outcomes))
	for i, o := range r.Outcomes {
		parts[i] = fmt.Sprintf("%s %d", strings.ReplaceAll(string(o.Outcome), "_", " "), o.Events)
	}
	text := fmt.Sprintf("%d (%s)", r.Events, strings.Join(parts, ", "))
	if r.DelegateEvents > 0 {
		text += fmt.Sprintf(", %d of them in delegate sessions", r.DelegateEvents)
	}
	return text
}

func pickUpText(r *usage.FreshReport) string {
	if !r.PickUp.Enough {
		return fmt.Sprintf("not shown, %d ready is below the minimum of %d", r.PickUp.Ready, r.MinSample)
	}
	return fmt.Sprintf("%.0f%% (%d of %d, root sessions)", r.PickUp.Rate*100, r.PickUp.Taken, r.PickUp.Ready)
}

func switchCostText(c usage.SwitchCost) string {
	if c.Status == usage.CompareCut {
		return "not shown, --days does not reach back to " + c.From.Format(reportDate)
	}
	text := spanText(c.Before, "before") + ", " + spanText(c.After, "after")
	switch {
	case c.Status == usage.CompareRunning:
		text += ", the check is due on " + c.Due.Format(reportDate)
	case c.Compared:
		text += fmt.Sprintf(", change %+.0f%%", c.Change*100)
	}
	return text
}

func spanText(s usage.SpanCost, side string) string {
	if s.Calls == 0 {
		return "no calls " + side
	}
	return fmt.Sprintf("%s %s (%d calls)", usage.HumanTokens(s.UnitsPerCall), side, s.Calls)
}

func firstCallText(r *usage.FreshReport) string {
	c := r.FirstCall
	switch {
	case c.Sessions == 0:
		return "none measured"
	case !c.Enough:
		return fmt.Sprintf("%s units (%d sessions, below the minimum of %d: notices use the configured value)", usage.HumanTokens(c.Median), c.Sessions, r.MinSample)
	}
	return fmt.Sprintf("%s units (%d sessions)", usage.HumanTokens(c.Median), c.Sessions)
}

func readsText(f usage.FreshReads) string {
	if f.Sessions == 0 {
		return "none measured"
	}
	text := fmt.Sprintf("median %d, total %d in %d sessions, %d of %d repeat a file that the source session read", f.Median, f.Reads, f.Sessions, f.Repeats, f.Compared)
	if f.SourceMissing > 0 {
		text += fmt.Sprintf(" (%d sessions left out: no source transcript)", f.SourceMissing)
	}
	return text
}
