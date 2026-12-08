package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/limits"
)

// usageProbe asks Claude Code for its usage report. The model is fixed to the
// cheapest tier and no flag changes it: reading a limit must not spend a
// top-tier one.
var usageProbe = []string{"claude", "-p", "/usage", "--model", "haiku"}

func usageRefreshCmd() *cobra.Command {
	var ifOlder time.Duration
	cmd := &cobra.Command{
		Use:   "refresh",
		Short: "Record the current limits with a Haiku one-shot of claude -p /usage",
		Long: `Runs 'claude -p /usage --model haiku' as a recorded one-shot delegation,
stores one snapshot per meter in ~/.wipnote/usage and prints the meters. Run it
inside a wipnote project: the delegation is recorded in that project's ledger.
One probe runs at a time; a second call exits 0 at once.

With --if-older, it prints nothing and skips the probe while the latest usage
report is younger. It also does nothing inside a probe or a delegate worker.
Claude Code hooks run it this way at session start and on each prompt, at most
once per usage.refreshMinutes (default 15, 0 turns it off). Their output goes
to ~/.wipnote/usage/refresh.log.`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return refreshUsage(cmd, cmd.Flags().Changed("if-older"), ifOlder)
		},
	}
	cmd.Flags().DurationVar(&ifOlder, "if-older", 0, "probe only when the latest usage report is at least this old")
	return cmd
}

// refreshUsage probes and stores under the probe lock. auto is an --if-older
// run, which stays silent whenever it has nothing to do.
func refreshUsage(cmd *cobra.Command, auto bool, ifOlder time.Duration) error {
	if auto && usageRefreshSuppressed() {
		return nil
	}
	store := limits.DefaultStore()
	unlock, ok, err := store.TryProbeLock(usageNow())
	if err != nil {
		return fmt.Errorf("lock usage refresh: %w", err)
	}
	if !ok {
		if !auto {
			fmt.Fprintln(cmd.ErrOrStderr(), "A usage refresh is already running.")
		}
		return nil
	}
	defer unlock()
	if auto {
		// Checked under the lock: a probe may have just finished.
		if fresh, err := store.Fresh(usageNow(), ifOlder); err != nil || fresh {
			return err
		}
		if err := store.MarkAttempt(usageNow()); err != nil {
			return err
		}
	}
	snaps, err := probeUsage(cmd.Context(), cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	if err := store.Append(snaps...); err != nil {
		return fmt.Errorf("store limit snapshots: %w", err)
	}
	if auto {
		return nil
	}
	return printUsage(cmd.OutOrStdout(), "text")
}

// probeUsage runs the probe through the ledgered one-shot path, headless, and
// parses the report in its raw log.
func probeUsage(ctx context.Context, stderr io.Writer) ([]limits.Snapshot, error) {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return nil, err
	}
	projectDir := filepath.Dir(wipnoteDir)
	store, err := runstore.New(projectDir)
	if err != nil {
		return nil, err
	}
	cwd, _ := os.Getwd()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer markProbeEnv()()
	res, err := oneshot.Run(ctx, oneshot.Options{
		Argv: usageProbe, Label: "usage probe", CallerSession: hooks.EnvSessionID(""), NoPane: true, Cwd: cwd, Root: projectDir,
		Settings: oneshot.LoadSettings(projectDir, stderr), Store: store, Ledger: delegationledger.NewStore(wipnoteDir),
		Stdout: io.Discard, Stderr: stderr,
	})
	if err != nil {
		return nil, err
	}
	rf, err := store.Run(res.RunID)
	if err != nil {
		return nil, err
	}
	log := filepath.Join(rf.Dir(), runstore.FileRawLog)
	if res.Exit != 0 {
		return nil, fmt.Errorf("usage probe: claude exited %d; see %s", res.Exit, log)
	}
	raw, _, err := rf.ReadFrom(runstore.FileRawLog, 0)
	if err != nil {
		return nil, err
	}
	snaps, err := limits.ParseUsageReport(bytes.NewReader(raw), usageNow())
	if err != nil {
		return nil, fmt.Errorf("usage probe: %w; see %s", err, log)
	}
	return snaps, nil
}
