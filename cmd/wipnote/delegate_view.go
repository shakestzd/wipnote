package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/shakestzd/wipnote/internal/delegate/render"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/spf13/cobra"
)

// delegateViewCmd is `wipnote delegate view <run-id>`: the plain Go viewer
// that runs in a run's pane (it replaces the retired herdr pane mod's Textual
// viewer, owner decision q-viewer=go-plain). It follows raw.log events,
// using the cleaned transcript at exit if raw.log had no transcript events.
func delegateViewCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "view <run-id>",
		Short: "Follow raw.log and use clean.md or clean.log at exit if there were no transcript events",
		Long: `Follow raw.log and show startup notes from clean.md.
Antigravity and Codex reviews show plain lines from raw.log once.
For ccx, follow clean.md alongside errors from raw.log.
Use clean.md or clean.log at exit if raw.log had no transcript events.
Diagnostics alone do not prevent this fallback.
If no answer arrives, runs with structured steps or plain lines show the log path.
Other runs show the end of clean.log.
Only structured reads and searches group together.
Commands stay visible, including Bash titles from clean.md.
Codex tool rows show available server and tool names without arguments.
Commands keep spaces and show ⏎ for newlines.
A ccx run stores commands without extra spaces and cuts them at 100 characters.
Commands wrap to three lines and show how many characters the viewer omitted.
✓ means exit code 0. ✗ marks a reported failure. • means no exit code.
When later steps finish first, the viewer shows the open call and repeats it with its result.
A shorter log keeps history and interrupts pending commands.
Read errors name the file and cause exit 1. Missing optional files are allowed.`,
		Args: cobra.ExactArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			wipnoteDir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			store, err := runstore.New(filepath.Dir(wipnoteDir))
			if err != nil {
				return err
			}
			rf, err := store.Run(args[0])
			if err != nil {
				return fmt.Errorf("delegate view: %w", err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return render.View(ctx, rf, cmd.OutOrStdout(), render.ViewOptions{Asks: viewAsks(wipnoteDir, rf)})
		},
	}
}

// viewAsks lists an interactive run's pending asks for the view; nil for a
// one-shot run (no session.json).
func viewAsks(wipnoteDir string, rf *runstore.RunFolder) func() []string {
	info, err := session.ReadInfo(rf)
	if err != nil || info.Run == "" {
		return nil
	}
	d, _, err := delegateSessionDeps(wipnoteDir)
	if err != nil {
		return nil
	}
	return func() []string {
		qs, _ := session.RunQuestions(d, info.Run)
		var out []string
		for _, q := range qs {
			out = append(out, fmt.Sprintf("%s %s: %s", q.Kind, q.ID, q.Text))
		}
		return out
	}
}
