package main

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

const delegateStopLong = `Records the worker's pids from herdr process-info, asks the agent to exit
(only when its input line holds no draft), waits until process-info shows the
shell alone, closes the pane, then checks each recorded pid. It never signals or
kills. The workers tab closes when its last worker stops. Prints
{run, name, pane_closed, tab_closed, survivors, why}; why always says why the
pane stayed open. Exits 1 when the pane was not closed. Run it before you
complete the work item: completing closes every open claim on it.

For a --worktree worker, stop also removes its worktree. The worktree stays when
it has changes, edits hidden by git's assume-unchanged or skip-worktree flags,
untracked files or a git operation in progress, or when a process of the worker
survived. Stop first archives the worktree's ignored files under the store (the
output gives archive). A failed archive keeps the worktree. Stop deletes branch
delegate/NAME only when the branch holds no commits past its base, or its
commits are in the default branch, on a remote-tracking ref, or in a merged
GitHub pull request. Otherwise the branch stays and holds the commits: the
output gives branch and branch_tip. A check that fails keeps both. A failed pull
request check does not matter when a remote-tracking ref has the commits.
kept_why says why anything was kept. "delegate spawn NEW --resume NAME"
recreates a removed worktree from its branch.`

// delegateStopCmd is `wipnote delegate stop NAME`: the verified stop. It
// prints {pane_closed, tab_closed, survivors[], why} and exits 1 when the
// pane stays open.
func delegateStopCmd() *cobra.Command {
	var wait time.Duration
	cmd := &cobra.Command{
		Use:   "stop NAME [--wait D]",
		Short: "Stop an interactive worker and close its pane only at a bare shell",
		Long:  delegateStopLong,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			wipnoteDir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			d, _, err := delegateSessionDeps(wipnoteDir)
			if err != nil {
				return err
			}
			res, err := session.Stop(cmd.Context(), d, args[0], session.StopOptions{ExitWait: wait})
			if err != nil {
				return err
			}
			if err := writeJSON(cmd.OutOrStdout(), res); err != nil {
				return err
			}
			if !res.PaneClosed {
				return fmt.Errorf("delegate stop: pane not closed: %s", res.Why)
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&wait, "wait", session.DefaultExitWait, "how long to wait for the agent to exit")
	return cmd
}
