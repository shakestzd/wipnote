package herdr

// Work-item pane labels: launches and feature start name the caller's herdr
// pane "<title> · <id>" so every herdr view shows why an agent is working.
// The label is best effort: outside herdr nothing runs, and the one call is
// bounded by LabelTimeout so it never holds up a launch.

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/slug"
)

const (
	// LabelWidth is the most runes a work-item label keeps.
	LabelWidth = slug.TitleWidth
	// LabelTimeout bounds the one herdr call that sets a work-item label.
	LabelTimeout = time.Second
)

// WorkLabel is the pane label for a work item: "<title> · <id>", in at most
// LabelWidth runes. The title leads because it is what a person reads. The id
// stays whole at the end, because `wipnote status --all` places an agent by
// the id in its label (internal/statusall); only the title is cut. An empty
// title gives the id alone.
func WorkLabel(id, title string) string {
	id = strings.TrimSpace(id)
	if id == "" || strings.TrimSpace(title) == "" {
		return slug.WorkTitle(id, title, LabelWidth)
	}
	tail := " · " + id
	return slug.WorkTitle(id, title, max(1, LabelWidth-utf8.RuneCountInString(tail))) + tail
}

// LabelCallerPane sets the caller's pane label through c. Outside herdr,
// with no caller pane or with a blank label it runs nothing and returns nil.
// Callers that must not fail on it ignore the error.
func LabelCallerPane(ctx context.Context, c Client, env Env, label string) error {
	if !env.InHerdr || env.CallerPane == "" || strings.TrimSpace(label) == "" {
		return nil
	}
	return c.Rename(ctx, env.CallerPane, label)
}
