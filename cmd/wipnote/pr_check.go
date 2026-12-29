package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/docs/guides"
	"github.com/shakestzd/wipnote/internal/prready"
)

func prCheckCmd() *cobra.Command {
	f := prOpenFlags{check: true}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Print the rules for a branch and what it breaks",
		Long: "Prints each rule with its limit in this repository, then each finding of the current branch\n" +
			"with the command that fixes it. It fails while there is one. It changes nothing and needs no\n" +
			"wipnote store. The hook judges an agent's git commit by the same rules.\n\n" +
			"Without --body-file it leaves the description out.",
		Args: cobra.NoArgs,
		RunE: prRun(func(ctx context.Context, out io.Writer) error { return runPRCheck(ctx, out, f) }),
	}
	fl := cmd.Flags()
	fl.StringVar(&f.title, "title", "", "title of the pull request")
	fl.StringVar(&f.bodyFile, "body-file", "", "file with the description")
	prBaseFlag(fl, &f.base)
	return cmd
}

func runPRCheck(ctx context.Context, out io.Writer, f prOpenFlags) error {
	p, err := newPROpen(ctx, out, f)
	unchanged := errors.Is(err, prready.ErrNoChange)
	if err != nil && !unchanged {
		return err
	}
	in, err := prready.NewInput(p.owner, p.branch)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Rules against %s:\n", p.branch.Base)
	for _, line := range prready.Limits(in) {
		fmt.Fprintln(out, "  "+line)
	}
	fmt.Fprintln(out)
	if unchanged && len(p.branch.Commits) == 0 {
		fmt.Fprintf(out, "The branch %s has no change to check.\n", p.branch.Name)
		return nil
	}
	in.Title, in.Body = p.title, p.body
	if f.bodyFile == "" {
		in = in.Without(prready.RuleSections)
	}
	_, err = printFindings(out, in, nil)
	return err
}

func prGuideCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "guide",
		Short: "Print how to shape, review, open and answer a pull request",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := io.WriteString(cmd.OutOrStdout(), guides.PullRequests)
			return err
		},
	}
}
