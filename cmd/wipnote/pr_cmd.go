package main

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/core/worktree"
)

func prCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "pr", Short: "Open a pull request and follow it until it is ready"}
	cmd.AddCommand(
		// one subcommand per line, in the order guide, needs, check, open, ready, follow
		prGuideCmd(),
		prNeedsCmd(),
		prCheckCmd(),
		prOpenCmd(),
		prReadyCmd(),
	)
	// An error can quote any name or text of the branch, so credentials in it
	// are masked here, for every subcommand.
	for _, sub := range cmd.Commands() {
		run := sub.RunE
		sub.RunE = func(cmd *cobra.Command, args []string) error {
			if err := run(cmd, args); err != nil {
				return errors.New(secretscan.Redact(err.Error()))
			}
			return nil
		}
	}
	return cmd
}

// prBaseFlag adds --base, which prBase then reads.
func prBaseFlag(fl *pflag.FlagSet, base *string) {
	fl.StringVar(base, "base", "", "branch the pull request merges into (default: origin's default branch)")
}

// prBase is the branch that the pull request of the checkout top merges into:
// the one that --base gave, or origin's default branch.
func prBase(ctx context.Context, top, given string) (string, error) {
	base := cmp.Or(given, worktree.DefaultBranch(ctx, top))
	if base == "" {
		return "", errors.New("this clone does not know origin's default branch: git fetch origin && git remote set-head origin --auto, or pass --base <branch>")
	}
	return base, nil
}

// prRun runs a pr command that writes to GitHub until it ends or is
// interrupted, and masks the credentials in its output.
func prRun(run func(context.Context, io.Writer) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return run(ctx, maskedWriter{cmd.OutOrStdout()})
	}
}

// maskedWriter masks the credentials in each write, which is a whole message.
type maskedWriter struct{ io.Writer }

func (w maskedWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(w.Writer, secretscan.Redact(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
