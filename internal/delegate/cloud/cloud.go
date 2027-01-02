// Package cloud starts a delegate worker in a harness's cloud, so its builds
// and tests leave the person's computer. Adapter is what a harness implements.
//
// A cloud session clones GitHub. A start therefore runs in wipnote's own clean
// clone of the project (clone.go), and refuses a branch with unpushed commits.
package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// Adapter starts and follows cloud sessions of one harness. A session belongs
// to a run of the run store, and every call names it by the run's id.
type Adapter interface {
	// Start starts a session. An error with no state is a refusal: nothing was
	// started and no run was made. Every other end is the session's state.
	Start(ctx context.Context, r StartRequest) (Session, error)
	// Look looks again at a start that had not ended, or whose pane is still
	// open, and returns the session.
	Look(ctx context.Context, runID string) (Session, error)
	// FollowUp sends a message to a started session as its next turn. It does
	// not read a reply. An error means that nothing was sent. A send whose
	// outcome is unknown is no error: the session then says why in Pending.
	FollowUp(ctx context.Context, runID, message string, pass cloudgate.Pass) (Session, error)
	// Halt ends the process on this computer that follows a running turn. It
	// does not end the vendor's session.
	Halt(runID string) (halted bool, err error)
}

// StartRequest is one start. RunID is the id of the run's ledger row, whose run
// folder Start makes. ProjectDir is a checkout of the project.
type StartRequest struct {
	RunID, ProjectDir, Branch, Brief, Environment string
	Managed                                       bool
	// Pass lets the start through the gate (package cloudgate).
	Pass cloudgate.Pass
}

// State is how far a start came.
type State string

const (
	StateRunning  State = "running"
	StateStarting State = "starting"  // the harness runs and has not answered
	StateStarted  State = "started"   // the cloud session exists
	StateWaiting  State = "waiting"   // a trust or sign-in prompt waits for the person
	StateFailed   State = "failed"    // the harness ended with no usable session
	StateTimedOut State = "timed_out" // still starting when the time was up
)

// ended reports a final state.
func (s State) ended() bool { return s == StateStarted || s == StateFailed }

// rank orders the states. A run's state never moves to a lower rank, so a run
// that waited for the person stays waiting until claude ends.
func (s State) rank() int {
	switch s {
	case StateTimedOut:
		return 1
	case StateWaiting:
		return 2
	case StateStarted, StateFailed:
		return 3
	}
	return 0
}

// Reason says why a record is in its state. It is one of a fixed list, because a
// screen can hold a credential: the text stays in the pane.
type Reason string

const (
	ReasonStream      Reason = "stream"
	ReasonPrompt      Reason = "prompt"
	ReasonNoAnswer    Reason = "no_answer"
	ReasonNotRun      Reason = "not_run"
	ReasonOtherBranch Reason = "other_branch"
	ReasonExitStatus  Reason = "exit_status"
	ReasonOutputCut   Reason = "output_cut"
	ReasonNoSession   Reason = "no_session"
	ReasonPaneClosed  Reason = "pane_closed"
	ReasonPaneOpen    Reason = "pane_open"
	ReasonNoProcess   Reason = "no_process"
	ReasonProcessGone Reason = "process_gone"
	ReasonHalted      Reason = "halted"
	ReasonNotSent     Reason = "not_sent"
	// These say why the outcome of a send is unknown (Session.Pending).
	ReasonSending         Reason = "sending"
	ReasonSendCut         Reason = "send_cut"
	ReasonSendExit        Reason = "send_exit"
	ReasonSendUnconfirmed Reason = "send_unconfirmed"
)

// The vendors' pages with the person's cloud sessions.
const (
	claudePage = "https://claude.ai/code"
	codexPage  = "https://chatgpt.com/codex"
)

const seePane = ". The pane is still open and holds the details"

var reasonTexts = map[Reason]string{
	ReasonStream:      "Codex failed or returned an incomplete JSON stream",
	ReasonPrompt:      "a folder-trust or sign-in prompt waits in the pane. Answer it there",
	ReasonNoAnswer:    "claude had not answered when the time was up" + seePane,
	ReasonNotRun:      "the start line did not run. If a pane was opened, it is still open",
	ReasonOtherBranch: "claude did not find the branch on GitHub and started from another one" + seePane,
	ReasonExitStatus:  "claude ended with an error" + seePane,
	ReasonOutputCut:   "the output is too long to read from its beginning, so a warning about the branch can be missing" + seePane,
	ReasonNoSession:   "claude ended and named no session that wipnote can read" + seePane,
	ReasonPaneClosed:  "the pane was closed before wipnote saw a session. If one was made, it is at " + claudePage,
	ReasonPaneOpen:    "the session started. Its pane is still open, because something runs in it or herdr did not close it. The next look tries again",
	ReasonNoProcess:   "the local Codex process did not start",
	ReasonProcessGone: "the local Codex process ended before its turn did. The cloud session may still run",
	ReasonHalted:      "wipnote ended the local Codex process. The cloud session may still run",

	ReasonNotSent: "the turn was not sent, because wipnote was stopped first. Use delegate send to send it again. If it was the first turn, use delegate stop to release the slot, and start again",

	ReasonSending:         "the message was saved, and its send was not seen to end. It may have been sent",
	ReasonSendCut:         "the send did not end in time. The message may have been sent",
	ReasonSendExit:        "claude ended with an error during the send. The message may have been sent",
	ReasonSendUnconfirmed: "claude did not confirm the message. It may have been sent",
}

// String is the reason in words for a person.
func (r Reason) String() string { return reasonTexts[r] }

// Session is a run's cloud record (runstore.FileCloud).
type Session struct {
	DefaultBranch string `json:"default_branch,omitempty"`
	DefaultCommit string `json:"default_commit,omitempty"`
	// ReportTurn numbers the newest turn. A number is never used twice, so each
	// turn has a report of its own.
	ReportTurn int `json:"report_turn,omitempty"`
	// Pending says why it is unknown whether the newest turn was sent. It is
	// empty once that is known.
	Pending Reason `json:"pending,omitempty"`
	// Sent is when the newest turn was sent, in Unix seconds.
	Sent int64 `json:"sent,omitempty"`
	// Body is the newest turn's reply. It is empty until that was read.
	Body string `json:"body,omitempty"`
	// Process is the local process that follows a Codex turn (core/procid).
	Process   string `json:"process,omitempty"`
	State     State  `json:"state"`
	Reason    Reason `json:"reason,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	URL       string `json:"url,omitempty"`
	Branch    string `json:"branch"`
	Commit    string `json:"commit"` // the branch's commit on GitHub at the start
	// Pane and TerminalID are the herdr pane of the start. A started session
	// has none once its pane is closed.
	Pane       string `json:"pane,omitempty"`
	TerminalID string `json:"terminal_id,omitempty"`
}

// turn is the newest turn's number. A record without one is at its first.
func (s Session) turn() int { return max(1, s.ReportTurn) }

// valid reports whether the state is a known one and has the fields it needs.
func (s Session) valid() bool {
	if s.Branch == "" || s.Commit == "" || (s.Reason != "" && s.Reason.String() == "") || (s.Pending != "" && s.Pending.String() == "") {
		return false
	}
	switch s.State {
	case StateRunning:
		return true
	case StateStarting:
		return s.Pane != "" && s.TerminalID != ""
	case StateWaiting, StateTimedOut:
		return s.Pane != "" && s.TerminalID != "" && s.Reason != ""
	case StateStarted:
		return s.SessionID != "" && s.URL != "" && (s.Pane == "") == (s.TerminalID == "")
	case StateFailed:
		return s.Reason != ""
	}
	return false
}

// PendingAge is how long the outcome of a send may stay unknown before a look
// settles it from GitHub, or calls it unknown.
const PendingAge = 15 * time.Minute

// stale reports whether the outcome of the newest send is unknown for too long.
func (s Session) stale() bool {
	return s.Pending != "" && time.Since(time.Unix(s.Sent, 0)) > PendingAge
}

// Refusals of a follow-up.
var (
	ErrNotStarted = errors.New("cloud: the run has no started cloud session")
	ErrBusy       = errors.New("cloud: the worker's turn is still running. Wait for it with delegate wait, then send again")
)

var errRecord = errors.New("cloud: the record has no known state or lacks a field that its state needs")

// advance moves a run's state on. decide makes the next record from the one that
// holds (empty before the first). A final state is never replaced, and no state
// moves back: the record then stays as it is.
func advance(run *runstore.RunFolder, decide func(Session) (Session, error)) (Session, error) {
	return update(run, func(s Session) (Session, error) {
		if s.State.ended() {
			return s, nil
		}
		next, err := decide(s)
		if err != nil || next.State.rank() < s.State.rank() {
			return s, err
		}
		return next, nil
	})
}

// update is the one way a run's record changes: read, change and save under the
// run's lock. It returns the record that holds now, or the changed one with an
// error when it could not be saved.
func update(run *runstore.RunFolder, change func(Session) (Session, error)) (Session, error) {
	return withRecord(run, func(s Session) (Session, error) {
		next, err := change(s)
		if err != nil || next == s {
			return s, err
		}
		return next, save(run, next)
	})
}

// withRecord runs fn with the run's record under its lock, for a caller that saves
// by itself. Nothing in fn may wait for the network: list and stop need the lock.
func withRecord(run *runstore.RunFolder, fn func(Session) (Session, error)) (Session, error) {
	release, err := filelock.GuardStrict(filepath.Join(run.Dir(), runstore.FileCloud))
	if err != nil {
		return Session{}, err
	}
	defer release()
	s, err := load(run)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Session{}, err
	}
	return fn(s)
}

// save writes the record. Its caller holds the run's lock. A failed start also ends the
// run; a started session goes on in the cloud, so its run stays open.
func save(run *runstore.RunFolder, s Session) error {
	if !s.valid() {
		return errRecord
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := run.WriteFile(runstore.FileCloud, append(data, '\n')); err != nil {
		return err
	}
	if s.State == StateFailed {
		return run.Finish(1, time.Now())
	}
	return nil
}

func load(run *runstore.RunFolder) (Session, error) {
	data, _, err := run.ReadFrom(runstore.FileCloud, 0)
	if err != nil {
		return Session{}, fmt.Errorf("cloud: run %s has no cloud record: %w", run.ID(), err)
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return Session{}, fmt.Errorf("cloud: run %s has an unreadable cloud record: %w", run.ID(), err)
	}
	if !s.valid() {
		return Session{}, fmt.Errorf("run %s: %w", run.ID(), errRecord)
	}
	return s, nil
}

func (cl clone) begin(ctx context.Context, store *runstore.Store, r StartRequest) (*runstore.RunFolder, Session, error) {
	commit, err := cl.prepare(ctx, r.ProjectDir, r.Branch)
	if err != nil {
		return nil, Session{}, err
	}
	s := Session{Branch: r.Branch, Commit: commit}
	s.DefaultBranch, s.DefaultCommit, err = defaultHead(ctx, cl.dir)
	if err != nil {
		return nil, Session{}, err
	}
	if r.Managed {
		heads, err := remoteHeads(ctx, cl.dir)
		if err != nil {
			return nil, Session{}, err
		}
		if heads[WorkBranch(r.RunID)] != "" || heads[reportBranch(r.RunID, 1)] != "" {
			return nil, Session{}, fmt.Errorf("cloud: work or result branch for %s already exists", r.RunID)
		}
	}
	run, err := store.CreateRun(r.RunID)
	if err != nil {
		return nil, Session{}, err
	}
	return run, s, nil
}
