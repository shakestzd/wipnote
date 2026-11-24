package main

// `wipnote pr` prepares a branch for a pull request (feat-a2deb179): audit
// the commits, record the review, rewrite to one commit per work item and
// print the facts for the description. The review itself stays with an agent.

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func prCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "Prepare a branch for a pull request: audit, reviewed, tidy, body",
		Long: `Prepare a branch for a pull request.

Each subcommand works on merge-base(--base, HEAD)..HEAD. The base defaults
to the branch origin/HEAD names, then main or master.

  audit     map commits and files to work items and list what to fix
  reviewed  record that an adversarial review covered the current tree
  tidy      rewrite the branch to one commit per work item
  body      print the facts and template for the description`,
	}
	cmd.AddCommand(prAuditCmd(), prReviewedCmd(), prTidyCmd(), prBodyCmd())
	return cmd
}

// prWorkDir is the root of the git work tree wipnote runs in.
func prWorkDir() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	root, err := prRepoRoot(cwd)
	if err != nil {
		return "", fmt.Errorf("not inside a git work tree: %w", err)
	}
	return root, nil
}

func prAuditCmd() *cobra.Command {
	var base string
	var jsonOut, gate bool
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "List each commit, work item and changed file, and what blocks a clean pull request",
		Long: `List each commit, work item and changed file on the branch, then the
problems that block a clean pull request, each with the command that fixes it.

Problems: a commit with no work item or several, a fixup or wip subject, a
work item spread over commits, a merge commit, uncommitted changes, and no
current review. --gate exits non-zero when any problem is listed.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := prWorkDir()
			if err != nil {
				return err
			}
			a, err := buildPRAudit(dir, base, defaultPRStore())
			if err != nil {
				return err
			}
			if jsonOut {
				err = writePRAuditJSON(cmd.OutOrStdout(), a)
			} else {
				writePRAudit(cmd.OutOrStdout(), a)
			}
			if err != nil {
				return err
			}
			if err := prAuditGateError(a, gate); err != nil {
				cmd.SilenceUsage = true
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "Base branch (default: the repo's default branch, else main)")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&gate, "gate", false, "Exit non-zero when any problem is listed")
	return cmd
}

func prReviewedCmd() *cobra.Command {
	var in prReviewInput
	cmd := &cobra.Command{
		Use:   "reviewed",
		Short: "Record that an adversarial review covered the current tree",
		Long: `Record that an adversarial review covered the current tree.

The record is one JSON line in a git note on HEAD^{tree}, under
refs/notes/wipnote-review. A rewrite that keeps the tree, such as
'wipnote pr tidy', keeps the record. Any new change makes it stale.
Refuses on uncommitted changes, and when --findings is greater than --fixed
with no --note to say why the rest stay open.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := prWorkDir()
			if err != nil {
				return err
			}
			cmd.SilenceUsage = true
			if err := recordPRReview(dir, in); err != nil {
				return err
			}
			tree, _ := prGit(dir, "rev-parse", "--short", "HEAD^{tree}")
			fmt.Fprintf(cmd.OutOrStdout(), "Recorded: %s reviewed tree %s (%d findings, %d fixed) in %s.\n",
				in.By, tree, in.Findings, in.Fixed, prReviewNotesRef)
			return nil
		},
	}
	cmd.Flags().StringVar(&in.By, "by", "", "The review tool or reviewer (required)")
	cmd.Flags().IntVar(&in.Findings, "findings", 0, "Number of findings the review raised")
	cmd.Flags().IntVar(&in.Fixed, "fixed", 0, "Number of findings fixed")
	cmd.Flags().StringVar(&in.Note, "note", "", "Why any open findings stay open")
	return cmd
}

func prTidyCmd() *cobra.Command {
	var base string
	var opts prTidyOptions
	cmd := &cobra.Command{
		Use:   "tidy",
		Short: "Rewrite the branch to one commit per work item, with a backup ref",
		Long: `Rewrite the branch to one commit per work item.

A work item's commits fold into its first commit, at that commit's place.
A fixup!, squash! or amend! commit folds into the commit it targets. A
commit with no work item, or several, stays as it is. The first commit's
message, author and date are kept, the other subjects become bullets, and
one Refs trailer plus every distinct Co-Authored-By and Claude-Session
trailer stay.

A backup ref refs/wipnote/backup/<branch>/<UTC time> is written first. A
conflict, or a final tree that differs from the old one, restores the
branch to it. Refuses on uncommitted changes, a merge commit, a rebase in
progress, a detached HEAD, or commits already on the upstream (unless
--allow-pushed). Never pushes.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := prWorkDir()
			if err != nil {
				return err
			}
			cmd.SilenceUsage = true
			_, err = runPRTidy(dir, base, opts, cmd.OutOrStdout())
			return err
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "Base branch (default: the repo's default branch, else main)")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Print the plan and change nothing")
	cmd.Flags().BoolVar(&opts.AllowPushed, "allow-pushed", false, "Rewrite commits the upstream already has")
	return cmd
}

func prBodyCmd() *cobra.Command {
	var base string
	cmd := &cobra.Command{
		Use:   "body",
		Short: "Print the facts and the repo's template for a pull request description",
		Long: `Print, as Markdown, the facts an agent needs to write the pull request
description: each work item's why, done-when, last gate, commits and files,
the unattributed commits, and the recorded review. Then print the repo's
pull request template verbatim, or a default outline when it has none.
Writes no claims of its own and never calls gh.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := prWorkDir()
			if err != nil {
				return err
			}
			return writePRBody(cmd.OutOrStdout(), dir, base, defaultPRStore())
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "Base branch (default: the repo's default branch, else main)")
	return cmd
}
