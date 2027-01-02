package models

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"time"
)

type ProgressNote struct {
	Kind      string    `json:"kind"`
	Text      string    `json:"text"`
	Time      time.Time `json:"time"`
	SessionID string    `json:"session_id,omitempty"`
}

type ProgressNotes []ProgressNote

func (n *Node) ProgressNotes() (ProgressNotes, error) {
	raw, ok := n.Properties["progress_notes"]
	if !ok {
		return ProgressNotes{}, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var notes ProgressNotes
	err = json.Unmarshal(data, &notes)
	return notes, err
}

func (n *Node) AppendProgressNote(note ProgressNote) error {
	notes, err := n.ProgressNotes()
	if err != nil {
		return err
	}
	n.Properties["progress_notes"] = append(notes, note)
	return nil
}

// Visible keeps the history in append order. Only the latest next action applies.
func (notes ProgressNotes) Visible() ProgressNotes {
	last := -1
	for i, n := range notes {
		if n.Kind == "next" {
			last = i
		}
	}
	out := ProgressNotes{}
	for i, n := range notes {
		if n.Kind != "next" || i == last {
			out = append(out, n)
		}
	}
	return out
}

func (n ProgressNote) String() string {
	return fmt.Sprintf("%s %s: %s", n.Time.UTC().Format(time.RFC3339), n.Kind, strings.Join(strings.Fields(n.Text), " "))
}

// The handoff readiness check reads these markers in the rendered brief.
const StateHeading = "## State of work"
const NoteBullet = "- "

// StateOfWork reserves space for state and next before filling a short brief
// with the most recent decisions, attempts and checks.
func (notes ProgressNotes) StateOfWork(lines int, shorten func(string) string) string {
	notes = notes.Visible()
	state, count := -1, len(notes)
	for i, n := range notes {
		if n.Kind == "state" {
			if state >= 0 {
				count--
			}
			state = i
		}
	}
	var rows []string
	for i, n := range notes {
		if n.Kind == "state" && i != state {
			continue
		}
		if lines > 0 && count >= lines && n.Kind != "next" && n.Kind != "state" {
			count--
			continue
		}
		if shorten != nil {
			n.Text = shorten(n.Text)
		}
		n.Text = noteMarkdown.Replace(html.EscapeString(n.Text))
		rows = append(rows, NoteBullet+n.String())
	}
	if len(rows) == 0 {
		rows = []string{"no notes yet"}
	}
	return StateHeading + "\n" + strings.Join(rows, "\n") + "\n"
}

var noteMarkdown = strings.NewReplacer(
	"\\", "\\\\", "*", "\\*", "_", "\\_", "`", "\\`", "[", "\\[", "]", "\\]", "~", "\\~",
)
