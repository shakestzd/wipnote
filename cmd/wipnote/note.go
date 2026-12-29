package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/spf13/cobra"
)

func noteCmd() *cobra.Command {
	var kind string
	cmd := &cobra.Command{Use: "note <item-id> --kind <kind> <text>", Short: "Record work in progress on a feature, bug or spike", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch kind {
			case "state", "decided", "failed", "verified", "next":
			default:
				return fmt.Errorf("--kind must be state, decided, failed, verified or next")
			}
			if strings.TrimSpace(args[1]) == "" || utf8.RuneCountInString(args[1]) > 600 {
				return fmt.Errorf("note text must contain 1 to 600 characters")
			}
			return withNoteItem(args[0], func(c *workitem.Collection, id string) error {
				_, err := c.Update(id, func(n *models.Node) error {
					return n.AppendProgressNote(models.ProgressNote{Kind: kind, Text: args[1], Time: time.Now().UTC(), SessionID: hooks.EnvSessionID("")})
				})
				return err
			})
		}}
	cmd.Flags().StringVar(&kind, "kind", "", "state, decided, failed, verified or next")
	cmd.AddCommand(noteListCmd())
	return cmd
}

func noteListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "list <item-id>", Short: "List progress notes in order", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withNoteItem(args[0], func(c *workitem.Collection, id string) error {
				n, err := c.Get(id)
				if err != nil {
					return err
				}
				notes, err := n.ProgressNotes()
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
			})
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
