package cloud

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// MaxWorkers is how many cloud runs one project may hold open.
const MaxWorkers = 6

// Service is the life of a cloud worker: the checks before its start, its slot,
// its turns, what it left behind and its end. Commands parse, call it and print.
//
// Every start goes through launch, and every message through Send. Reading a
// worker never closes its row: Stop does, and the one-shot calls in oneshot.go
// close their own.
type Service struct {
	Deps session.Deps
	// Link records commits on a work item. Nil records none.
	Link func(workItem string, commits []string) error
	// GitHub reads CI for Result. Nil leaves it out.
	GitHub gitwatch.Runner
	// Adapter returns a harness's adapter. Nil uses the real ones.
	Adapter func(harness string) Adapter

	// Abort closes when the person asks a second time to stop. Nil never does.
	Abort <-chan struct{}

	mu    sync.Mutex
	polls map[string]*remotePoll
}

// NewService returns a Service whose own waits look through it.
func NewService(d session.Deps) *Service {
	svc := &Service{Deps: d, polls: map[string]*remotePoll{}}
	svc.Deps.CloudLook = svc.Look
	return svc
}

func (svc *Service) adapter(harness string) Adapter {
	if svc.Adapter != nil {
		return svc.Adapter(harness)
	}
	if harness == "claude" {
		return &Claude{Store: svc.Deps.Store, Herdr: svc.Deps.Herdr}
	}
	return &Codex{Store: svc.Deps.Store}
}

// Choose returns the harness to use: the given one, else an installed one.
func (svc *Service) Choose(harness string) (string, error) {
	if harness == "" {
		harness = "codex"
		if _, err := exec.LookPath(harness); err != nil {
			harness = "claude"
		}
	}
	if harness != "codex" && harness != "claude" {
		return "", errors.New("cloud supports codex or claude")
	}
	if harness == "claude" && svc.Deps.Herdr == nil {
		return "", errors.New("Claude cloud needs a terminal in Herdr. Use --harness codex outside Herdr")
	}
	return harness, nil
}

// Find returns the newest run with that name, and whether it is a cloud run.
func (svc *Service) Find(name string) (delegationledger.Record, bool, error) {
	rows, err := svc.Deps.Ledger.ReadAll()
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Name == name {
			return rows[i], rows[i].Mode == delegationledger.ModeCloud, err
		}
	}
	return delegationledger.Record{}, false, err
}

// WorkerRequest is one worker to start. An empty Name or Base gets a default.
type WorkerRequest struct {
	Name, Harness, WorkItem, CallerSession string
	ProjectDir, Base, Brief                string
	// Review asks for an answer only: no branch and no commits.
	Review bool

	oneShot bool // finish waits for the run and closes it
}

const reviewOnly = "\nReview only. Do not change files or push commits."

// Start starts a worker in the harness's proved environment.
func (svc *Service) Start(ctx context.Context, q WorkerRequest) (delegationledger.Record, Session, error) {
	environment, err := svc.provedEnvironment(q.Harness)
	if err != nil {
		return delegationledger.Record{}, Session{}, err
	}
	return svc.launch(ctx, q, environment)
}

// launch is the one way to a vendor: it checks the text, takes a slot and the
// ledger row, and gives both back when the start fails.
func (svc *Service) launch(ctx context.Context, q WorkerRequest, environment string) (delegationledger.Record, Session, error) {
	id := delegationledger.NewRunID()
	row := delegationledger.Record{ID: id, Mode: delegationledger.ModeCloud, Name: q.Name, Harness: q.Harness, WorkItem: q.WorkItem, CallerSession: q.CallerSession}
	if row.Name == "" {
		row.Name = "cloud-" + id[4:]
	}
	if !session.ValidName(row.Name) {
		return row, Session{}, session.ErrBadName
	}
	if q.Base == "" {
		var err error
		if q.Base, err = CurrentBranch(ctx, q.ProjectDir); err != nil {
			return row, Session{}, err
		}
	}
	if q.Review {
		q.Brief += reviewOnly
	}
	if err := errors.Join(CheckText(q.Base), CheckText(q.Brief)); err != nil {
		return row, Session{}, err
	}
	svc.releaseAllDead()
	if err := svc.own(id, q.oneShot); err != nil {
		return row, Session{}, err
	}
	if err := session.ReserveCloud(svc.Deps, row, room); err != nil {
		svc.disown(id)
		return row, Session{}, err
	}
	s, err := svc.start(ctx, row, StartRequest{RunID: id, ProjectDir: q.ProjectDir, Branch: q.Base, Brief: q.Brief, Environment: environment, Managed: !q.Review, Pass: cloudgate.Grant()})
	if err != nil {
		err = errors.Join(err, svc.end(id, 1))
	}
	if err != nil || !q.oneShot {
		svc.disown(id)
	}
	return row, s, err
}

// start starts the session of a reserved row. A row that was stopped meanwhile
// gets no session, as far as this computer can end it.
func (svc *Service) start(ctx context.Context, row delegationledger.Record, r StartRequest) (Session, error) {
	a := svc.adapter(row.Harness)
	s, err := a.Start(ctx, r)
	if err == nil && s.State == StateFailed {
		err = errors.New(s.Reason.String())
	}
	if err != nil {
		return s, err
	}
	now, ok, err := svc.Deps.Ledger.Get(row.ID)
	if err == nil && ok && !now.IsOpen() {
		_, haltErr := a.Halt(row.ID)
		err = errors.Join(fmt.Errorf("cloud worker %s was stopped during its start. Stop its session by hand in %s at %s", row.Name, row.Harness, sessionPage(row.Harness, s)), haltErr)
	}
	return s, err
}

// room refuses a name that is in use and a project with no free slot.
func room(rows []delegationledger.Record, name string) error {
	n := 0
	for _, r := range rows {
		if !r.IsOpen() {
			continue
		}
		if r.Name == name {
			return fmt.Errorf("%w: %s", session.ErrLiveName, name)
		}
		if r.Mode == delegationledger.ModeCloud {
			n++
		}
	}
	if n >= MaxWorkers {
		return fmt.Errorf("delegate: at cloud cap of %d. Read a finished worker with delegate result, then release its slot with delegate stop", MaxWorkers)
	}
	return nil
}

// withTurnLock runs fn under the one lock that sends and closes of a run share, so no
// turn starts on a closed row and no row closes under a turn that is being sent.
func (svc *Service) withTurnLock(id string, fn func() error) error {
	run, err := svc.Deps.Store.Run(id)
	if err != nil { // no run folder: no start got far enough for a turn
		return fn()
	}
	release, err := filelock.GuardStrict(filepath.Join(run.Dir(), "turns"))
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// end closes the row of a run that wipnote itself finished.
func (svc *Service) end(id string, code int) error {
	return svc.withTurnLock(id, func() error {
		_, err := svc.Deps.Ledger.CloseIfOpen(id, delegationledger.CloseInfo{Exit: &code, Reason: delegationledger.EndExit})
		return err
	})
}

// Send gives an open worker its next turn. A session with Pending set means that
// it is unknown whether the message was sent.
func (svc *Service) Send(ctx context.Context, r delegationledger.Record, text string) (Session, error) {
	var s Session
	err := svc.withTurnLock(r.ID, func() error {
		now, ok, err := svc.Deps.Ledger.Get(r.ID)
		if err != nil {
			return err
		}
		if !ok || !now.IsOpen() {
			return fmt.Errorf("cloud worker %s is closed", r.Name)
		}
		if _, err := svc.provedEnvironment(r.Harness); err != nil {
			return err
		}
		a := svc.adapter(r.Harness)
		if _, err := a.Look(ctx, r.ID); err != nil {
			return err
		}
		s, err = a.FollowUp(ctx, r.ID, text, cloudgate.Grant())
		return err
	})
	return s, err
}
