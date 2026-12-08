package main

// The automatic probe runs claude directly. It adds no delegation ledger row
// and no run folder, which a probe every 15 minutes would pile up.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// probeDrain is how long output may stay open after claude's result line.
const probeDrain = 2 * time.Second

// killProbeGroup stops the probe and what it started; tests observe it.
var killProbeGroup = killGroup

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

// probeUsageDirect runs the probe argv and parses its output in memory. Only
// output that reaches claude's result line counts, so a cut report stores
// nothing.
func probeUsageDirect(ctx context.Context) ([]limits.Snapshot, error) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, usageProbeTimeout)
	defer cancel()
	args := append([]string{"--output-format", "stream-json", "--verbose"}, usageProbe[1:]...)
	cmd := exec.Command(usageProbe[0], args...)
	cmd.Env = launcher.AppendOrReplaceEnv(os.Environ(), usageProbeEnv+"=1", headlessHookEnv+"=1")
	out, whole, err := runInGroup(ctx, cmd)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("usage probe: %w", ctx.Err())
	}
	// claude may still be up after its result, until the group kill ends it.
	if err != nil && !(whole && endedByKill(err)) {
		return nil, fmt.Errorf("usage probe: claude: %w", err)
	}
	if !whole {
		return nil, errors.New("usage probe: claude's output stopped before its result line")
	}
	return limits.ParseUsageReport(bytes.NewReader(out), usageNow())
}

// runInGroup runs cmd and returns its output, and whether that output holds a
// whole result line. It kills the process group before Wait reaps cmd: until
// then the group's id cannot pass to an unrelated group.
func runInGroup(ctx context.Context, cmd *exec.Cmd) (out []byte, whole bool, err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, false, err
	}
	defer r.Close()
	cmd.Stdout = w
	ownGroup(cmd)
	err = cmd.Start()
	_ = w.Close() // the child holds its own copy
	if err != nil {
		return nil, false, err
	}
	var buf bytes.Buffer
	result, eof := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(eof)
		whole = readOutput(r, &buf, result)
	}()
	select {
	case <-eof:
	case <-ctx.Done():
	case <-result:
		select {
		case <-eof:
		case <-ctx.Done():
		case <-time.After(probeDrain):
		}
	}
	killProbeGroup(cmd)
	select {
	case <-eof:
	case <-time.After(probeDrain): // a process outside the group holds the pipe
		_ = r.Close()
		<-eof
	}
	err = cmd.Wait()
	return buf.Bytes(), whole, err
}

// readOutput copies r into buf until it ends. It closes result at the first
// line that is a complete stream-json result, and reports whether one came.
func readOutput(r io.Reader, buf *bytes.Buffer, result chan<- struct{}) (whole bool) {
	lines := bufio.NewReader(r)
	for {
		line, err := lines.ReadBytes('\n')
		buf.Write(line)
		var rec struct {
			Type string `json:"type"`
		}
		if !whole && json.Unmarshal(line, &rec) == nil && rec.Type == "result" {
			whole = true
			close(result)
		}
		if err != nil {
			return whole
		}
	}
}
