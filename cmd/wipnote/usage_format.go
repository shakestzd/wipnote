package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// actionSum is one action kind's count and characters saved.
type actionSum struct {
	Count int   `json:"count"`
	Saved int64 `json:"saved_chars"`
}

func countOf(s *actionSum) int {
	if s == nil {
		return 0
	}
	return s.Count
}

func savedOf(s *actionSum) int64 {
	if s == nil {
		return 0
	}
	return s.Saved
}

// topSubjects renders the five most frequent subjects as "go test 12, find 3".
func topSubjects(m map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var rows []kv
	for k, v := range m {
		rows = append(rows, kv{k, v})
	}
	if len(rows) == 0 {
		return "none"
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].v > rows[j].v || rows[i].v == rows[j].v && rows[i].k < rows[j].k })
	parts := make([]string, 0, 5)
	for i, r := range rows {
		if i == 5 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d", r.k, r.v))
	}
	return strings.Join(parts, ", ")
}

func pct(part, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return part / total * 100
}

// bar is a 30-cell text bar for part of total.
func bar(part, total float64) string {
	n := int(pct(part, total)*30/100 + 0.5)
	return strings.Repeat("█", n) + strings.Repeat("·", 30-n)
}

func humanSpan(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%.1fd", d.Hours()/24)
	case d >= time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func clipName(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func printImages(w io.Writer, rows []usage.ImageRow) {
	if len(rows) == 0 {
		return
	}
	fmt.Fprintln(w, "\nImage results, by tool (not in the characters above)")
	for _, r := range rows {
		fmt.Fprintf(w, "  %-28s %d image(s), %s characters of encoded data\n", clipName(r.Tool, 28), r.Images, usage.HumanTokens(float64(r.EncodedChars)))
	}
}

func printUnreadable(w io.Writer, rows []usage.Unreadable) {
	if len(rows) == 0 {
		return
	}
	fmt.Fprintln(w, "\nNot read, so left out of this report")
	for _, u := range rows {
		fmt.Fprintln(w, "  "+u.String())
	}
}
