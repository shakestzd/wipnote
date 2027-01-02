package cloud

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// Waits, used where a Claude leaves its own at zero.
const (
	DefaultStartTimeout = 2 * time.Minute
	DefaultSendTimeout  = time.Minute
)

// screenLines is how much of the pane a look reads.
const screenLines = 200

// Claude is the Adapter for Claude Code. claude --cloud needs a terminal, so a
// start runs in a herdr pane beside the caller. Nothing here types into the
// pane after the start line: a prompt is the person's to answer.
type Claude struct {
	Store *runstore.Store
	Herdr herdr.Client
	// StartTimeout, SendTimeout and Poll are the defaults when zero.
	StartTimeout, SendTimeout, Poll time.Duration
}

var _ Adapter = (*Claude)(nil)

// Start implements Adapter. It holds the clone's lock until claude ends, asks
// the person something or runs out of time, so a second start waits for it.
func (c *Claude) Start(ctx context.Context, r StartRequest) (Session, error) {
	if c.Herdr == nil {
		return Session{}, session.ErrNotInHerdr
	}
	if err := CheckText(r.Brief); err != nil {
		return Session{}, err
	}
	bin, err := claudeBinary(ctx)
	if err != nil {
		return Session{}, err
	}
	cl := cloneFor(c.Store.Root())
	if err := cl.checkPlace(ctx, c.Store.Root(), r.ProjectDir); err != nil {
		return Session{}, err
	}
	release, err := filelock.GuardStrict(cl.dir)
	if err != nil {
		return Session{}, err
	}
	defer release()
	if err := c.refuseBusy(ctx, cl); err != nil {
		return Session{}, err
	}
	run, s, err := cl.begin(ctx, c.Store, r)
	if err != nil {
		return Session{}, err
	}
	s.State = StateStarting
	if r.Managed {
		s.ReportTurn = 1
	}
	if err := c.launch(ctx, run, cl, bin, r.prompt(s.Commit, true), r, &s); err != nil {
		s.State, s.Reason = StateFailed, ReasonNotRun
		s, endErr := c.finish(run, func(Session) (Session, error) { return s, nil })
		return s, errors.Join(err, endErr)
	}
	return c.await(ctx, run)
}

// launch opens the pane and types the start line. The record and the clone's
// holder are on disk before the line is typed.
func (c *Claude) launch(ctx context.Context, run *runstore.RunFolder, cl clone, bin, brief string, r StartRequest, s *Session) error {
	if err := cloudgate.Admit(r.Pass, []string{bin, "--cloud", brief, "--environment", r.Environment}); err != nil {
		return err
	}
	if err := writeRunFiles(run, s.Branch, brief, runstore.HostHerdr); err != nil {
		return err
	}
	pane, err := c.Herdr.Split(ctx, "", herdr.Right, cl.dir)
	if err != nil {
		return fmt.Errorf("cloud: no pane for the start: %w", err)
	}
	s.Pane = string(pane)
	p, err := c.Herdr.Get(ctx, pane)
	if err != nil || p.TerminalID == "" {
		return fmt.Errorf("cloud: herdr cannot name the terminal of new pane %s (%v)", pane, err)
	}
	s.TerminalID = p.TerminalID
	if err := session.AwaitShell(ctx, c.Herdr, pane, 0, c.Poll); err != nil {
		return err
	}
	if _, err := advance(run, func(Session) (Session, error) { return *s, nil }); err != nil {
		return err
	}
	if err := cl.hold(run.ID()); err != nil {
		return err
	}
	err = session.RunInOwnPane(ctx, c.Herdr, s.pane(), paneLine(cl.dir, bin, run, r.Environment))
	// A call that was cut off may still have typed the line, so the pane decides.
	if err != nil && !errors.Is(err, herdr.ErrTimeout) && ctx.Err() == nil {
		return fmt.Errorf("cloud: herdr would not run the start line in %s: %w", pane, err)
	}
	_ = c.Herdr.Rename(ctx, pane, paneTitle(s.Branch))
	return nil
}

func paneTitle(branch string) string { return "cloud start: " + branch }

func writeRunFiles(run *runstore.RunFolder, branch, brief, host string) error {
	return errors.Join(
		run.WriteLabel(paneTitle(branch)),
		run.WriteHost(host),
		run.WriteStart(time.Now()),
		run.WriteFile(runstore.FileBrief, []byte(brief)),
	)
}

// await looks at the pane until the start leaves StateStarting or the time is
// up. A herdr call that fails is tried again until then.
func (c *Claude) await(ctx context.Context, run *runstore.RunFolder) (Session, error) {
	timeout, poll := orDefault(c.StartTimeout, DefaultStartTimeout), orDefault(c.Poll, session.DefaultPoll)
	deadline := time.Now().Add(timeout)
	for {
		s, err := c.look(ctx, run)
		if s.State != StateStarting {
			return s, err
		}
		if time.Now().After(deadline) {
			s, saveErr := advance(run, func(s Session) (Session, error) {
				s.State, s.Reason = StateTimedOut, ReasonNoAnswer
				return s, nil
			})
			return s, errors.Join(err, saveErr)
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-time.After(poll):
		}
	}
}

// Look implements Adapter.
func (c *Claude) Look(ctx context.Context, runID string) (Session, error) {
	run, err := c.Store.Run(runID)
	if err != nil {
		return Session{}, err
	}
	s, err := load(run)
	if err != nil {
		return s, err
	}
	if s.State.ended() && (s.State == StateFailed || s.Pane == "") {
		return s, cloneFor(c.Store.Root()).free(runID)
	}
	if c.Herdr == nil && s.State.ended() {
		return s, nil // the pane stays for a look from inside herdr
	}
	if c.Herdr == nil {
		return s, session.ErrNotInHerdr
	}
	return c.look(ctx, run)
}

// look moves the run on from what its pane shows, and closes the pane of a start
// that succeeded. Any other pane stays open for the person.
func (c *Claude) look(ctx context.Context, run *runstore.RunFolder) (Session, error) {
	s, err := c.finish(run, func(s Session) (Session, error) { return c.observe(ctx, run, s) })
	if err != nil || s.State != StateStarted {
		return s, err
	}
	return update(run, func(s Session) (Session, error) {
		if s.Pane == "" { // another look closed it
			return s, nil
		}
		if !session.CloseIdlePane(ctx, c.Herdr, s.pane(), 0, c.Poll) {
			s.Reason = ReasonPaneOpen
			return s, nil
		}
		s.Pane, s.TerminalID, s.Reason = "", "", ""
		return s, nil
	})
}

// finish is advance, and frees the clone when the run's state is final.
func (c *Claude) finish(run *runstore.RunFolder, decide func(Session) (Session, error)) (Session, error) {
	s, err := advance(run, decide)
	if err != nil || !s.State.ended() {
		return s, err
	}
	return s, cloneFor(c.Store.Root()).free(run.ID())
}

// observe reads the start's pane once.
func (c *Claude) observe(ctx context.Context, run *runstore.RunFolder, s Session) (Session, error) {
	pane := herdr.PaneID(s.Pane)
	p, err := c.Herdr.Get(ctx, pane)
	if herdr.IsAbsent(err) || (err == nil && p.TerminalID != s.TerminalID) {
		s.State, s.Reason = StateFailed, ReasonPaneClosed
		return s, nil
	}
	if err != nil {
		return s, err
	}
	status, exited, err := exitStatus(run) // before the screen, which then holds all output
	if err != nil {
		return s, err
	}
	screen, err := c.Herdr.PaneRead(ctx, pane, screenLines)
	if err != nil && !errors.Is(err, herdr.ErrBadReply) { // an empty screen is a bad reply
		return s, err
	}
	return read(s, screen, run.ID(), status, exited), nil
}

// pane names the start's pane and its terminal for the session package.
func (s Session) pane() session.Info {
	return session.Info{Name: "cloud start", Pane: s.Pane, TerminalID: s.TerminalID}
}

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}
