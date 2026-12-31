package render

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// A message has no action.
type paneEntry struct {
	queries               []string
	thinking              bool
	diagnostic            bool
	action, text, failure string
	unknown               bool
	running               bool
	started               time.Time
	elapsed               time.Duration
	targets               []string
}

func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

func (e paneEntry) summary() (string, string) {
	if e.action == "$" {
		return "$ " + strings.ReplaceAll(expandTabs(stripControls(e.text)), "\n", "⏎"), ""
	}
	if !e.groupable() {
		return trimSpace(collapse(stripControls(e.action + " " + e.text))), ""
	}
	if len(e.targets) == 0 {
		return fmt.Sprintf("Search %d×", len(e.queries)), details(e.queries, 3)
	}
	seen := make(map[string]bool)
	var names []string
	for _, target := range e.targets {
		if !seen[target] {
			names = append(names, filepath.Base(target))
			seen[target] = true
		}
	}
	label := fmt.Sprintf("Read %d files", len(names))
	if len(names) == 1 {
		label = "Read 1 file"
	}
	if len(e.queries) > 0 {
		label += fmt.Sprintf(", searched %d×", len(e.queries))
	}
	return label, details(names, 2)
}

func details(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s +%d", strings.Join(names[:2], ", "), len(names)-2)
}

func (e paneEntry) groupable() bool { return len(e.targets)+len(e.queries) > 0 }

func groupSteps(entries []paneEntry) []paneEntry {
	var rows []paneEntry
	for _, e := range entries {
		if e.action == "" && e.text == "" && len(rows) > 0 && rows[len(rows)-1].action != "" {
			continue
		}
		if len(rows) > 0 && e.groupable() {
			prev := &rows[len(rows)-1]
			if prev.groupable() {
				prev.unknown = prev.unknown || e.unknown
				prev.targets = append(prev.targets, e.targets...)
				prev.queries = append(prev.queries, e.queries...)
				if prev.elapsed > 0 && e.elapsed > 0 {
					prev.elapsed += e.elapsed
				} else {
					prev.elapsed = 0
				}
				continue
			}
		}
		rows = append(rows, e)
	}
	return rows
}
