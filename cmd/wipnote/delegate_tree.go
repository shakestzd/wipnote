package main

import (
	"fmt"
	"io"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/container"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// delegateListCmd is `wipnote delegate list`: runs with worker readiness.
func delegateListCmd() *cobra.Command {
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "list [--all] [--json]",
		Short: "List delegation runs and worker readiness",
		Long: `Lists the open runs (every run with --all). An interactive worker's state is
one of starting, ready, working, question, done, idle_no_result, idle_shell,
blocked (a folder-trust dialog, named) and gone; a one-shot or ended run's is
running, ended, failed (a non-zero exit) or gone. GROUP is the run's Projects
Overview group: Working, Waiting on you, Ready for review, Landing, Idle or
Resolved. list also renames and pins a worker's herdr agent once it appears,
records bound sessions in the ledger, and keeps each worker's state and pull
request state in its run folder (state.json) for the orchestra band and tree.

list matches pull requests from the worker's start until the next independent
worker starts on that branch. A resume keeps the original start. An open pull
request wins, then the most recently updated match. If GitHub reports more
than 20 pull requests on a branch, list uses the saved pull request state.
Without a saved result, the worker's own state determines its group.

The group follows the pull request of a --worktree worker's branch, unless the
run is working or waits on you: an open one is Ready for review, an approved or
queued one Landing, a merged one Resolved. list reads them all from GitHub with
one gh call, in at most a few seconds. When that fails, each run keeps its
state's own group and stderr says so. A run without a worktree of its own works
on its caller's branch, so no pull request is looked up for it.

--json prints an array of runs with these fields: run, mode, name, harness,
model, work_item, pane, state, detail, sessions, open, group, pr_state (open,
approved, queued, merged or closed), caller_session
(the session that spawned the run), worktree (a --worktree worker's own
checkout, listed open or closed while its folder exists), branch (the branch
that worktree was created on, not its current HEAD) and started (RFC 3339 UTC). A field with no
value is left out, except run, mode, harness, state, open and group.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runDelegateList(cmd, all, asJSON) },
	}
	cmd.Flags().BoolVar(&all, "all", false, "include ended runs")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// runDelegateList prints the runs; it is the one delegate command that asks
// GitHub for pull requests.
func runDelegateList(cmd *cobra.Command, all, asJSON bool) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	d, _, err := delegateSessionDeps(wipnoteDir)
	if err != nil {
		return err
	}
	d.PRStates = delegatePRStates(delegateGHRunner(paths.CodeRoot(filepath.Dir(wipnoteDir))), cmd.ErrOrStderr())
	// Container workers' files written after their run's last
	// fold (a late SessionEnd) reach the host's ledgers here.
	d.Errors = &onceWriter{w: cmd.ErrOrStderr(), seen: map[string]bool{}}
	_, foldErr := container.FoldPending(wipnoteDir)
	container.Report(d.Errors, foldErr)
	rows, err := session.List(cmd.Context(), d, all)
	if err != nil {
		return err
	}
	if asJSON {
		if rows == nil {
			rows = []session.Row{}
		}
		return writeJSON(cmd.OutOrStdout(), rows)
	}
	return printRows(cmd, rows)
}

// onceWriter drops a repeated write: listing folds an open worker's run a
// second time, and that fold repeats the refusals that still stand.
type onceWriter struct {
	w    io.Writer
	seen map[string]bool
}

func (o *onceWriter) Write(p []byte) (int, error) {
	if o.seen[string(p)] {
		return len(p), nil
	}
	o.seen[string(p)] = true
	return o.w.Write(p)
}

func printRows(cmd *cobra.Command, rows []session.Row) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "no open delegation runs")
		return err
	}
	tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tNAME\tHARNESS\tMODEL\tWORK ITEM\tPANE\tGROUP\tSTATE\tDETAIL")
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Run, r.Name, r.Harness, r.Model, r.WorkItem, r.Pane, r.Group.Label(), r.State, r.Detail)
	}
	return tw.Flush()
}

// delegateTreeCmd is `wipnote delegate tree`: caller, runs, worker sessions
// and sub-agents.
func delegateTreeCmd() *cobra.Command {
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "tree [--all] [--json]",
		Short: "Show caller sessions, their runs, worker sessions and sub-agents",
		Long: `Shows the current session's runs as a tree (every caller with --all, or when no
session is known): caller, run, worker session (a /clear adds one), sub-agent.
Each run shows its state and Overview group. An open worker's state and every
run's pull request state are the ones the last list observed (tree itself asks
herdr and GitHub nothing).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			wipnoteDir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			d, _, err := delegateSessionDeps(wipnoteDir)
			if err != nil {
				return err
			}
			caller := ""
			if !all {
				caller = hooks.EnvSessionID("")
			}
			nodes, err := session.Tree(d, caller)
			if err != nil {
				return err
			}
			if asJSON {
				if nodes == nil {
					nodes = []session.CallerNode{}
				}
				return writeJSON(cmd.OutOrStdout(), nodes)
			}
			session.RenderTree(cmd.OutOrStdout(), nodes)
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "every caller session")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}
