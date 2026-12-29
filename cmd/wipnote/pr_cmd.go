package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/secretscan"
)

func prCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "pr", Short: "Open a pull request and follow it until it is ready"}
	cmd.AddCommand(
		// one subcommand per line, in the order needs, open, ready, follow
		prNeedsCmd(),
		prOpenCmd(),
		prReadyCmd(),
		prFollowCmd(),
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
