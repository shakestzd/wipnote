package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// Who ends a run. A process that ends one says so with a file in the run
// folder, named ending-<process>-<n> after itself (procid: pid and start time).
// While that process lives, every other process that finds the worker gone
// leaves the run to it (workerLost): the worker left because it was asked to,
// and only the process that asked knows how the run ended. A process that died
// blocks nothing, and where the system names no process there is no file and
// every loss is acted on. An older wipnote writes no file either.

const endingPrefix = "ending-"

// endingNote is what a gone worker's detail adds while its run is being ended.
const endingNote = "; another wipnote process is ending the run"

// endingSettle bounds how long a wait leaves a worker that left with no answer
// to the process ending its run. From the worker's exit to the closed row takes
// that process a second or two.
var endingSettle = 30 * time.Second

var endingCount atomic.Int64

// HoldEnd says that this process ends run, until release. Calls with the
// returned deps see a lost worker as it is; everyone else's leave it alone. Deps
// that already end the run are returned as they are.
func HoldEnd(d Deps, run string) (held Deps, release func()) {
	release = func() {}
	if d.ends(run) {
		return d, release
	}
	d.endRun, d.endFile = run, ""
	rf, err := d.Store.Run(run)
	if err != nil {
		return d, release
	}
	self, ok := procid.Self()
	if !ok {
		return d, release
	}
	name := fmt.Sprintf("%s%s-%d", endingPrefix, self, endingCount.Add(1))
	path := filepath.Join(rf.Dir(), name)
	// Only a new file: one that is there (a FIFO, a symlink) is never opened.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return d, release
	}
	_ = f.Close()
	d.endFile = name
	return d, func() { _ = os.Remove(path) }
}

// ends reports that these deps end run.
func (d Deps) ends(run string) bool { return run != "" && d.endRun == run }

// endedByOther reports that a live process other than d's holder ends the run.
func endedByOther(d Deps, rf *runstore.RunFolder) bool {
	entries, err := os.ReadDir(rf.Dir())
	if err != nil {
		return false
	}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), endingPrefix)
		if !ok || e.Name() == d.endFile {
			continue
		}
		if i := strings.LastIndex(rest, "-"); i > 0 && procid.Alive(rest[:i]) {
			return true
		}
	}
	return false
}

// endingWait bounds a wait's looks at a run that another process ends.
type endingWait struct{ since time.Time }

// over reports that the other process took too long; the worker is gone then,
// and the run stays open for that process to close.
func (w *endingWait) over(res *WaitResult) bool {
	if !res.ending {
		w.since = time.Time{}
		return false
	}
	if w.since.IsZero() {
		w.since = time.Now()
	}
	if time.Since(w.since) < endingSettle {
		return false
	}
	res.Outcome = OutcomeGone
	return true
}

// lookToStop observes the worker for a stop and checks that the pane is its
// own. notOwn says why it is not; a pane that went away between the two looks
// is an absent one.
func lookToStop(ctx context.Context, d Deps, rf *runstore.RunFolder, info Info) (ob Observation, notOwn string) {
	ob, _ = observe(ctx, d, rf, info)
	if ob.PaneGone {
		return ob, ""
	}
	ok, why := ownPane(ctx, d.Herdr, info)
	if ok {
		return ob, ""
	}
	if again, _ := observe(ctx, d, rf, info); again.PaneGone {
		return again, ""
	}
	return ob, why
}

// leaveToOther waits, at most a stop's exit wait, until the process that ends
// the run has closed it, and reports that end as the stop's result. It is false
// when that process died or takes too long: the stop then ends the run itself.
// The caller holds no end of its own, so two stops never wait for each other.
func leaveToOther(ctx context.Context, d Deps, rf *runstore.RunFolder, info Info, o StopOptions, res *StopResult) bool {
	wait, poll := o.bounds()
	deadline := time.Now().Add(wait)
	for {
		alive := endedByOther(d, rf) // before the row: it closes the row first
		if r, ok, err := d.Ledger.Get(info.Run); err == nil && ok && !r.IsOpen() {
			res.Ended = r.EndReason
			break
		}
		left := time.Until(deadline)
		if !alive || left <= 0 || sleepCtx(ctx, min(poll, left)) != nil {
			return false
		}
	}
	if res.PaneClosed = paneAbsent(ctx, d, info); !res.PaneClosed {
		res.Why = fmt.Sprintf("another wipnote process ended the run; pane %s stays open", info.Pane)
	}
	return true
}

// paneAbsent reports that herdr positively says the worker's pane is gone.
func paneAbsent(ctx context.Context, d Deps, info Info) bool {
	_, err := d.Herdr.Get(ctx, herdr.PaneID(info.Pane))
	return herdr.IsAbsent(err)
}
