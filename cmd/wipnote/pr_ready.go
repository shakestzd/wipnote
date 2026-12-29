package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/propen"
)

func prReadyCmd() *cobra.Command {
	var base string
	cmd := &cobra.Command{
		Use:   "ready",
		Short: "Mark the branch's reviewed pull request ready, after the owner agreed",
		Long: "Takes the draft pull request of the current branch out of draft. Run it when the owner of\n" +
			"the project agreed. It needs a review by wipnote pr open that says merge with no blocking\n" +
			"finding, for exactly the files that GitHub has as the pull request's head and for the same\n" +
			"base.\n\n" +
			"GitHub cannot mark a pull request ready only at a given commit. So the command reads the\n" +
			"pull request again after the mark, and sets it back to draft when its commit or base changed\n" +
			"in between. For that short time it was ready. A push after the second read is not seen.\n" +
			"When GitHub refuses the mark, or does not show the pull request open and ready after it,\n" +
			"the command fails, changes nothing more and prints the state it finds.",
		Args: cobra.NoArgs,
		RunE: prRun(func(ctx context.Context, out io.Writer) error {
			return runPRReady(ctx, out, gitwatch.ExecRunner{Timeout: prCallTimeout}, base)
		}),
	}
	prBaseFlag(cmd.Flags(), &base)
	return cmd
}

func runPRReady(ctx context.Context, out io.Writer, r gitwatch.Runner, base string) error {
	branch, err := gitwatch.Git(ctx, r, "branch", "--show-current")
	if err != nil {
		return err
	}
	if branch = strings.TrimSpace(branch); branch == "" {
		return errors.New("no branch is checked out: git switch <branch>")
	}
	if base, err = prBase(ctx, ".", base); err != nil {
		return err
	}
	notes, err := branchNotes(branch)
	if err != nil {
		return err
	}
	repo, _, err := gitwatch.OriginRepo(ctx, r)
	if err != nil {
		return err
	}
	pr, err := gitwatch.FindOpenPR(ctx, r, repo, branch, base)
	if errors.Is(err, gitwatch.ErrNoPR) {
		return fmt.Errorf("%s has no open pull request into %s: wipnote pr open", branch, base)
	}
	if err != nil {
		return err
	}
	tree, err := propen.TreeOf(ctx, r, pr)
	if err != nil {
		return err
	}
	rec, ok := propen.FindPass(notes, tree, pr.Base)
	if !ok {
		return fmt.Errorf("pull request #%d has no review that says merge for commit %s into %s: wipnote pr open", pr.Number, pr.HeadSHA, pr.Base)
	}
	if !pr.Draft {
		fmt.Fprintf(out, "Pull request #%d is ready already: %s\n", pr.Number, pr.URL)
		return nil
	}
	if err := propen.MarkReady(ctx, r, repo, pr); err != nil {
		return err
	}
	fmt.Fprintf(out, "Pull request #%d is ready, reviewed by %s: %s\n", pr.Number, rec.Reviewer, pr.URL)
	return nil
}

// branchNotes are the notes of the item that owns the branch.
func branchNotes(branch string) ([]string, error) {
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return nil, err
	}
	item, err := gitlink.Adopt(filepath.Dir(dir), branch, "")
	if err != nil {
		return nil, err
	}
	if item == "" {
		return nil, fmt.Errorf("no work item owns %s, so it has no review: wipnote pr open", branch)
	}
	notes, err := readNotes(item)
	return texts(notes), err
}
