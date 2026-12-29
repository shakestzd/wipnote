package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

func ciStatusCmd() *cobra.Command {
	var jsonOut bool
	var workItem string
	cmd := &cobra.Command{
		Use:   "status [pr|branch]",
		Short: "Show a pull request's CI checks and linked work item",
		Long: "Read a pull request's checks through gh and summarise them. The argument is a PR\n" +
			"number or a head branch; with none, the current branch's PR, else your newest open PR.\n" +
			"--work-item <id> picks the PR of a branch the store records for that item, else the\n" +
			"newest PR whose title or head branch names the id.\n" +
			"A missing or signed-out gh, or any failed gh read, reports not-available and exits 0.\n\n" +
			"Report in this order: failed checks with links (cancelled counts as failed), review\n" +
			"blockers, conflicts ('computing' is not a conflict), a red base branch (so a PR's own\n" +
			"failure is not mistaken for a broken base), then stale worktrees with their reasons.\n" +
			"Report stale worktrees only: never remove a worktree or branch. In Claude Code with\n" +
			"the wipnote mods loaded, /ci-pane follows the same data live beside the chat.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if workItem != "" {
				if len(args) == 1 {
					return fmt.Errorf("pass a PR argument or --work-item, not both")
				}
				return runCIStatusWorkItem(cmd.Context(), os.Stdout, gitwatch.ExecRunner{}, workItem, jsonOut)
			}
			arg := ""
			if len(args) == 1 {
				arg = args[0]
			}
			return runCIStatus(cmd.Context(), os.Stdout, gitwatch.ExecRunner{}, arg, jsonOut)
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output the snapshot as JSON")
	cmd.Flags().StringVar(&workItem, "work-item", "", "Show the PR linked to this work item (by its recorded branch, else by the id in the title or head branch)")
	return cmd
}

// runCIStatus builds the snapshot for arg and writes it to w.
func runCIStatus(ctx context.Context, w io.Writer, r gitwatch.Runner, arg string, jsonOut bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	snap, err := gitwatch.BuildSnapshot(ctx, r, arg, time.Now)
	if err != nil {
		return err
	}
	if jsonOut {
		return writeJSON(w, snap)
	}
	writeSnapshotText(w, snap)
	return nil
}

// writeSnapshotText is the full text summary that ci status prints and ci
// watch repeats on every change.
func writeSnapshotText(w io.Writer, snap *gitwatch.Snapshot) {
	writeCIStatusText(w, snap)
	writeBranchText(w, snap)
	writeBaseRelease(w, snap)
	writeNotes(w, snap)
}

// writeCIStatusText prints a title line, the counts, and every check that
// is not pass or skipping (already sorted fail first) with its link.
func writeCIStatusText(w io.Writer, s *gitwatch.Snapshot) {
	if !s.Available {
		fmt.Fprintf(w, "CI status not available: %s\n", s.Reason)
		return
	}
	if s.PR == nil {
		fmt.Fprintf(w, "CI status: %s\n", s.Reason)
		return
	}
	fmt.Fprintf(w, "PR #%d %s (%s -> %s, %s)\n", s.PR.Number, s.PR.Title, s.PR.Branch, s.PR.Base, s.PR.State)
	if s.WorkItem != "" {
		fmt.Fprintf(w, "work item: %s\n", s.WorkItem)
	}
	c := s.Counts
	fmt.Fprintf(w, "checks: %d pass, %d fail, %d pending, %d other (%d total)\n",
		c.Pass, c.Fail, c.Pending, c.Other, c.Total)
	for _, ch := range s.Checks {
		if ch.Bucket == gitwatch.BucketPass || ch.Bucket == gitwatch.BucketSkipping {
			continue
		}
		name := ch.Name
		if ch.Workflow != "" {
			name = ch.Workflow + " / " + ch.Name
		}
		fmt.Fprintf(w, "  %-8s %s  %s\n", ch.Bucket, name, ch.Link)
	}
	writeReviewLine(w, s.Review)
}

// writeReviewLine prints "review: <decision> · <n> open threads · merge
// <state>", where a mergeability still being computed shows as computing.
func writeReviewLine(w io.Writer, rv *gitwatch.Review) {
	if rv == nil {
		return
	}
	merge := rv.MergeState
	if rv.Mergeable == gitwatch.MergeableComputing {
		merge = gitwatch.MergeableComputing
	}
	line := fmt.Sprintf("review: %s · %d open threads · merge %s", rv.Decision, rv.ThreadsOpen, merge)
	if len(rv.Requested) > 0 {
		line += " · requested " + strings.Join(rv.Requested, ", ")
	}
	fmt.Fprintln(w, line)
}

// writeBranchText prints the local branch health line and one line per stale
// worktree. It prints nothing when there is no such section.
func writeBranchText(w io.Writer, s *gitwatch.Snapshot) {
	if b := s.Branch; b != nil {
		if b.Base != "" {
			fmt.Fprintf(w, "branch: %d ahead, %d behind %s · %d dirty · %d unpushed\n",
				b.Ahead, b.Behind, b.Base, b.Dirty, b.Unpushed)
		} else {
			fmt.Fprintf(w, "branch: %s · %d dirty · %d unpushed\n", b.Name, b.Dirty, b.Unpushed)
		}
	}
	for _, wt := range s.Worktrees {
		if len(wt.Stale) == 0 {
			continue
		}
		reasons := make([]string, 0, len(wt.Stale))
		for _, r := range wt.Stale {
			if r == gitwatch.StaleIdle {
				r = fmt.Sprintf("idle %dd", wt.IdleDays)
			}
			reasons = append(reasons, r)
		}
		fmt.Fprintf(w, "stale worktree %s (%s): %s\n", wt.Path, wt.Branch, strings.Join(reasons, ", "))
	}
}

// writeNotes prints each section's note once, after every section.
func writeNotes(w io.Writer, s *gitwatch.Snapshot) {
	for _, n := range s.Notes {
		fmt.Fprintf(w, "note: %s\n", n)
	}
}
