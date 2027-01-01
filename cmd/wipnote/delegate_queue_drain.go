package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// queueTickEvery is how often wait and watch drain the queue; tests shorten it.
var queueTickEvery = spawnqueue.DrainTick

// queueDrainer drains the project's queue for one command. It never waits
// for the queue lock: a process that holds it is draining already. It never
// fails its command: an error is a warning on errOut, printed once for the
// same message.
type queueDrainer struct {
	cmd        *cobra.Command
	q          *spawnqueue.Queue
	wipnoteDir string
	warned     map[string]bool
}

// newQueueDrainer is nil where nothing is drained: in a worker, whose own
// verbs (reply, inbox) start nobody else's workers, in a container worker,
// which writes only its own files, and outside a project.
func newQueueDrainer(cmd *cobra.Command) *queueDrainer {
	if inWorker() {
		return nil
	}
	q, wipnoteDir, err := projectSpawnQueue()
	if err != nil {
		return nil
	}
	return &queueDrainer{cmd: cmd, q: q, wipnoteDir: wipnoteDir, warned: map[string]bool{}}
}

// inWorker reports that this process is a worker's own, or a container
// worker's: it starts nobody else's workers, so it neither drains nor queues.
func inWorker() bool {
	return containerwrite.Active() || os.Getenv(session.RunEnv) != ""
}

// drain starts the queued workers that have room now. With nothing queued it
// reads one file size. Once ctx is done it does nothing.
func (d *queueDrainer) drain(ctx context.Context) {
	if d == nil || ctx.Err() != nil || !d.q.Pending() {
		return
	}
	errOut := d.cmd.ErrOrStderr()
	st, err := newQueueStarter(errOut, d.wipnoteDir)
	var events []spawnqueue.Event
	if err == nil {
		events, _, err = d.q.TryDrain(ctx, st)
	}
	reportDrain(errOut, events)
	if err != nil && !d.warned[err.Error()] {
		d.warned[err.Error()] = true
		warnDrain(errOut, err)
	}
}

// waitOptions are the options of a wait or watch: it follows a queued name,
// and drains the queue on a slow tick while it runs.
func (d *queueDrainer) waitOptions(timeout time.Duration) session.WaitOptions {
	o := session.WaitOptions{Timeout: timeout}
	if d != nil {
		o.Starts, o.Tick, o.TickEvery = d.q, d.drain, queueTickEvery
	}
	return o
}

// drainBefore is the drain at the end of a wait or watch: a worker that ended
// left room. It runs inside the wait's own deadline, so after a timeout it
// starts nothing and waits for nothing.
func (d *queueDrainer) drainBefore(ctx context.Context, deadline time.Time) {
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	d.drain(ctx)
}

// drainSpawnQueue is the drain that follows a delegator's verb.
func drainSpawnQueue(cmd *cobra.Command) {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	newQueueDrainer(cmd).drain(ctx)
}

// reportDrain says what a drain started or stopped. A start that still waits
// is not repeated on every verb: delegate queue lists it.
func reportDrain(errOut io.Writer, events []spawnqueue.Event) {
	for _, e := range events {
		switch e.Outcome {
		case spawnqueue.OutcomeStarted:
			fmt.Fprintf(errOut, "wipnote: queued start %s started as run %s\n", e.Name, e.Run)
		case spawnqueue.OutcomeFailed:
			fmt.Fprintf(errOut, "wipnote: queued start %s failed (%d of %d): %s\n", e.Name, e.Attempts, spawnqueue.MaxAttempts, e.Reason)
		case spawnqueue.OutcomeStopped:
			fmt.Fprintf(errOut, "wipnote: queued start %s (%s) stopped: %s. See wipnote delegate queue\n", e.Name, e.ID, e.Reason)
		}
	}
}

func warnDrain(errOut io.Writer, err error) {
	if err != nil {
		fmt.Fprintf(errOut, "wipnote: warning: spawn queue: %v\n", err)
	}
}

// queueDrainSkips are the delegate verbs that do not drain when they end:
// the ones a pane, a status line or a worker runs, the ones that only read
// settings or the queue, and wait and watch, which drain themselves.
var queueDrainSkips = map[string]bool{"wait": true, "watch": true, "inbox": true, "reply": true, "boot": true, "run-pane": true, "status-line": true, "queue": true, "cancel": true,
	"install-layout": true, "doctor": true, "profiles": true, "import-orch": true, "view": true}

// drainAfterVerb is delegate's PersistentPostRun.
func drainAfterVerb(cmd *cobra.Command, _ []string) {
	if queueDrainSkips[cmd.Name()] {
		return
	}
	if f := cmd.Flags().Lookup("queue"); f != nil && f.Changed {
		return // spawn --queue drained already
	}
	drainSpawnQueue(cmd)
}
