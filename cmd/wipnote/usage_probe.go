package main

// The automatic probe runs claude directly. It adds no delegation ledger row
// and no run folder, which a probe every 15 minutes would pile up.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/internal/launcher"
	"github.com/shakestzd/wipnote/internal/limits"
)

// usageProbeTimeout bounds an unattended probe; tests shorten it.
var usageProbeTimeout = 90 * time.Second

// autoRefreshUsage is the --if-older run; the caller holds the probe lock.
// Each attempt leaves one line in refresh.log.
func autoRefreshUsage(ctx context.Context, store *limits.Store, ifOlder time.Duration) error {
	due, err := store.ClaimAttempt(usageNow(), ifOlder)
	if err != nil || !due {
		return err
	}
	snaps, err := probeUsageDirect(ctx)
	if err == nil {
		err = store.Append(snaps...)
	}
	outcome := fmt.Sprintf("ok: %d meters", len(snaps))
	if err != nil {
		outcome = "failed: " + err.Error()
	}
	return errors.Join(err, store.LogAttempt(usageNow(), outcome))
}

// probeUsageDirect runs the probe argv and parses its output in memory. Its
// process group dies at the deadline, and again once claude has exited.
func probeUsageDirect(ctx context.Context) ([]limits.Snapshot, error) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, usageProbeTimeout)
	defer cancel()
	args := append([]string{"--output-format", "stream-json", "--verbose"}, usageProbe[1:]...)
	cmd := exec.CommandContext(ctx, usageProbe[0], args...)
	cmd.Env = launcher.AppendOrReplaceEnv(os.Environ(), usageProbeEnv+"=1", headlessHookEnv+"=1")
	// A child that outlives claude is past the reach of the context's cancel.
	defer killGroupOnCancel(cmd)()
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("usage probe: %w", ctx.Err())
	}
	// ErrWaitDelay means claude exited 0 and a child still held its output.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return nil, fmt.Errorf("usage probe: claude: %w", err)
	}
	return limits.ParseUsageReport(bytes.NewReader(out), usageNow())
}
