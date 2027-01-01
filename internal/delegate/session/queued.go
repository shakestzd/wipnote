package session

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// Who decides a run's boot. A worker's boot and a queue that gives up on a
// start both try to make the file boot-claim in the run folder, with their
// word in it. The file is made by a hard link, which fails when the name
// exists, so exactly one of them wins, with no lock and no process id: either
// the worker boots, or the run is closed and its start line can never boot it.
const (
	bootClaimFile = "boot-claim"
	bootBooted    = "booted"
	bootClosed    = "closed"
)

// claimBoot claims the run's boot as word. It returns the word that holds the
// boot, and made: whether this call is the one that wrote it.
func claimBoot(rf *runstore.RunFolder, word string) (who string, made bool, err error) {
	tmp, err := os.CreateTemp(rf.Dir(), ".boot-claim-*")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(word)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", false, err
	}
	claim := filepath.Join(rf.Dir(), bootClaimFile)
	if err = os.Link(tmp.Name(), claim); err == nil {
		return word, true, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return "", false, err
	}
	who, err = bootClaim(rf)
	return who, false, err
}

// bootClaim is the word that holds the run's boot, "" when nobody claimed it.
// A claim that cannot be read is an error, never "nobody": the run may have
// booted.
func bootClaim(rf *runstore.RunFolder) (string, error) {
	data, err := os.ReadFile(filepath.Join(rf.Dir(), bootClaimFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

// AdmitBoot lets a worker's start line boot run: the run must be an open
// interactive run that nobody closed before its boot, and only for the one
// call that makes the claim: a start line that is typed or run twice starts
// one worker. delegate boot calls it before it starts anything.
func AdmitBoot(d Deps, run string) (*runstore.RunFolder, error) {
	row, ok, err := d.Ledger.Get(run)
	if err != nil || !ok || !row.IsOpen() || row.Mode != delegationledger.ModeInteractive {
		return nil, fmt.Errorf("delegate boot: run %s is not an open interactive run (err %v)", run, err)
	}
	rf, err := d.Store.Run(run)
	if err != nil {
		return nil, err
	}
	switch who, made, err := claimBoot(rf, bootBooted); {
	case err != nil:
		return nil, fmt.Errorf("delegate boot: run %s: %w", run, err)
	case who != bootBooted:
		return nil, fmt.Errorf("delegate boot: run %s was closed before its worker booted; nothing was started", run)
	case !made:
		return nil, fmt.Errorf("delegate boot: run %s already booted; a second worker was not started", run)
	}
	return rf, nil
}

// QueueStarter starts the queue's workers with Spawn. Options turns a request
// into the spawn's options; Load is the load guard, "" when there is room.
type QueueStarter struct {
	D       Deps
	Options func(spawnqueue.Request) (SpawnOptions, error)
	Load    func() string
}

var _ spawnqueue.Starter = QueueStarter{}

// ErrQueuedChanged: the work a queued start was for changed while it waited.
// The request stops with the reason.
var ErrQueuedChanged = errors.New("delegate: the queued start no longer fits")

// Refusal is the load guard's refusal, or that this process has no terminal
// to start a worker in.
func (s QueueStarter) Refusal() string {
	if s.D.Herdr == nil {
		return "this wipnote process has no herdr pane or hc terminal to start a worker in"
	}
	if s.Load != nil {
		return s.Load()
	}
	return ""
}

func (s QueueStarter) NewRunID() string { return delegationledger.NewRunID() }

// RunState reads what became of an earlier attempt. A run folder that is gone
// tells only when the sweep can have taken it: its row ended that long ago.
func (s QueueStarter) RunState(run string) (spawnqueue.RunState, error) {
	row, ok, err := s.D.Ledger.Get(run)
	if err != nil || !ok {
		return spawnqueue.RunNone, err
	}
	rf, err := s.D.Store.Run(run)
	who := ""
	if err == nil {
		if who, err = bootClaim(rf); err != nil {
			return spawnqueue.RunNone, fmt.Errorf("delegate: run %s: boot claim: %w", run, err)
		}
	}
	switch {
	case who == bootBooted:
		return spawnqueue.RunBooted, nil
	case err != nil && !row.IsOpen() && s.D.now().Sub(row.Ended) >= runstore.DefaultSweepAge:
		return spawnqueue.RunLost, nil
	}
	return spawnqueue.RunUnbooted, nil
}

// CloseUnbooted claims the run's boot as closed, then takes the run's slot,
// by run id, closes its pane while that pane still holds its terminal, and
// closes its row, as a spawn that fails does. It reports true and changes
// nothing when the worker claimed its boot first.
func (s QueueStarter) CloseUnbooted(ctx context.Context, run string) (bool, error) {
	rf, info, _ := loadInfo(s.D.Store, run) // no session.json: the start died before it wrote one
	if rf != nil {
		who, _, err := claimBoot(rf, bootClosed)
		if err != nil {
			return false, fmt.Errorf("delegate: run %s: %w", run, err)
		}
		if who == bootBooted {
			return true, nil
		}
		if who != bootClosed { // only the word closed allows recovery
			return false, fmt.Errorf("delegate: run %s: boot claim holds %q", run, who)
		}
	}
	_ = withWorkers(s.D.Store, func(w *Workers) error {
		_, err := unplaceOwn(ctx, s.D, w, run, info)
		return err
	})
	closeAbandoned(s.D, run, rf)
	return false, dropUnbootedCheckout(info)
}

// dropUnbootedCheckout removes the checkout of a --worktree run that never
// booted, so the next attempt finds its branch free. Only an untouched one is
// removed: one with changes is kept and ends the request.
func dropUnbootedCheckout(info Info) error {
	if info.Worktree == "" {
		return nil
	}
	if kept, why := worktree.RemoveIfClean(paths.CodeRoot(info.ProjectDir), info.Worktree, info.Branch, info.BaseSHA); kept {
		return fmt.Errorf("%w: its checkout %s was kept (%s); remove it or use another name", ErrQueuedChanged, info.Worktree, why)
	}
	return nil
}

// Start spawns the worker of r as run r.RunID.
func (s QueueStarter) Start(ctx context.Context, r spawnqueue.Request) error {
	o, err := s.Options(r)
	if err != nil {
		return err
	}
	o.RunID = r.RunID
	_, err = Spawn(ctx, s.D, o)
	return err
}

// Classify says what a failed start means: a full tab or no terminal waits, a
// live worker on the name or the item, or work that changed while the start
// waited, ends the request, anything else is a failed attempt.
func (s QueueStarter) Classify(err error) spawnqueue.Kind {
	switch {
	case errors.Is(err, ErrAtCap), errors.Is(err, ErrNotInHerdr):
		return spawnqueue.Wait
	case errors.Is(err, ErrLiveWorker), errors.Is(err, ErrLiveName), errors.Is(err, ErrQueuedChanged):
		return spawnqueue.End
	}
	return spawnqueue.Fail
}
