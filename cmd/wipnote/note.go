package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/spf13/cobra"
)

func noteCmd() *cobra.Command {
	var kind string
	var allowHostPaths bool
	cmd := &cobra.Command{Use: "note <item-id> --kind <kind> <text>", Short: "Record work in progress on a feature, bug or spike", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return addNote(args[0], kind, args[1], allowHostPaths)
		}}
	cmd.Flags().StringVar(&kind, "kind", "", "state, decided, failed, verified or next")
	cmd.Flags().BoolVar(&allowHostPaths, "allow-host-paths", false, "bypass host-local path check in note text")
	cmd.AddCommand(noteListCmd())
	return cmd
}

// addNote validates one note and appends it to the item.
func addNote(item, kind, text string, allowHostPaths bool) error {
	if err := validateNote(kind, text, allowHostPaths); err != nil {
		return err
	}
	return withNoteItem(item, func(c *workitem.Collection, id string) error {
		_, err := c.Update(id, func(n *models.Node) error {
			return n.AppendProgressNote(models.ProgressNote{Kind: kind, Text: text, Time: time.Now().UTC(), SessionID: hooks.EnvSessionID("")})
		})
		return err
	})
}

// readNotes returns every note of the item, in the order they were added.
func readNotes(item string) (notes models.ProgressNotes, err error) {
	err = withNoteItem(item, func(c *workitem.Collection, id string) error {
		n, err := c.Get(id)
		if err != nil {
			return err
		}
		notes, err = n.ProgressNotes()
		return err
	})
	return notes, err
}

// validateNote runs before the write, because a stored note reaches a tracked
// file and every brief. The secret refusal does not repeat the text.
func validateNote(kind, text string, allowHostPaths bool) error {
	switch kind {
	case "state", "decided", "failed", "verified", "next":
	default:
		return fmt.Errorf("--kind must be state, decided, failed, verified or next")
	}
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 600 {
		return fmt.Errorf("note text must contain 1 to 600 characters")
	}
	if secretscan.Match([]byte(text)) {
		return fmt.Errorf("note text looks like it holds a credential, so it was not stored\n" +
			"  Remove the value. If it is no credential, reword text such as \"key: value\" or \"token=value\".")
	}
	return validateDescriptionForHostPaths(text, allowHostPaths)
}

func noteListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "list <item-id>", Short: "List progress notes in order", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			notes, err := readNotes(args[0])
			if err != nil {
				return err
			}
			visible := notes.Visible()
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(visible)
			}
			for _, note := range visible {
				cmd.Println(note)
			}
			return nil
		}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print JSON")
	return cmd
}

func withNoteItem(raw string, fn func(*workitem.Collection, string) error) error {
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	id, err := workitem.ResolvePartialID(dir, raw)
	if err != nil {
		return err
	}
	p, err := workitem.Open(dir, "wipnote-cli")
	if err != nil {
		return err
	}
	defer p.Close()
	c := editCollectionForID(p, id)
	if c == nil {
		return fmt.Errorf("expected a feature, bug or spike ID")
	}
	return fn(c, id)
}
