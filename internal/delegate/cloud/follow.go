package cloud

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// A wait looks at a run twice a second. It asks GitHub for a report at once, and
// then ever more rarely. A failed call is only one that is tried again.
const (
	firstRemotePoll   = 2 * time.Second
	maxRemotePoll     = 30 * time.Second
	remotePollTimeout = 30 * time.Second
	listPollTimeout   = 10 * time.Second // list asks for each worker with a stale send
)

// remotePoll is when a turn's report may be asked for again.
type remotePoll struct {
	turn  int
	next  time.Time
	pause time.Duration
	err   error // of the last call
}

// reportReady is ReportReady at the pace of remotePoll. The error is the last
// call's, and a later call may still succeed.
func (svc *Service) reportReady(ctx context.Context, id string, s Session, limit time.Duration) (bool, error) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	p := svc.polls[id]
	if p == nil || p.turn != s.turn() {
		p = &remotePoll{turn: s.turn(), pause: firstRemotePoll}
		svc.polls[id] = p
	}
	if time.Now().Before(p.next) {
		return false, p.err
	}
	call, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ready, err := ReportReady(call, svc.Deps.Store, id, s)
	if ctx.Err() == nil { // else the wait is over, and its end is no answer
		p.err = err
	}
	p.next, p.pause = time.Now().Add(p.pause), min(2*p.pause, maxRemotePoll)
	return ready && err == nil, p.err
}

// Look is session.Deps.CloudLook: one look at a run for list, and for wait and
// watch with wait set. Those ask GitHub for a report, and every look does for a
// send whose outcome stayed unknown too long. It closes no row but that of a
// one-shot run whose command was killed.
func (svc *Service) Look(ctx context.Context, r delegationledger.Record, wait bool) (session.WaitResult, bool) {
	res := session.WaitResult{Name: r.Name, Run: r.ID}
	if outcome, detail, ok := svc.lookAtStart(r); ok {
		res.Outcome, res.Detail = outcome, detail
		return res, outcome != ""
	}
	s, err := svc.adapter(r.Harness).Look(ctx, r.ID)
	if err == nil && s.SessionID != "" && r.LastWorkerSession() != s.SessionID {
		_, err = svc.Deps.Ledger.Enrich(r.ID, delegationledger.Enrichment{WorkerSessions: []string{s.SessionID}})
	}
	res.Turn = s.turn()
	switch {
	case err != nil:
		res.Outcome, res.Detail = session.OutcomeBlocked, err.Error()
	case s.State == StateFailed:
		res.Outcome, res.Detail = session.OutcomeGone, s.Reason.String()
	case s.State == StateWaiting:
		res.Outcome, res.Detail = session.OutcomeBlocked, s.Reason.String()
	case s.Body != "":
		res.Outcome, res.Detail = session.OutcomeDone, s.Body
	case !wait && (s.State == StateTimedOut || s.State == StateStarting) && !svc.ownerLives(r.ID):
		res.Outcome, res.Detail = session.OutcomeBlocked, ReasonNoAnswer.String() // no command waits for it any more
	default:
		return svc.lookForReport(ctx, r, s, wait, res)
	}
	return res, true
}

// lookForReport is Look for a turn without a reply.
func (svc *Service) lookForReport(ctx context.Context, r delegationledger.Record, s Session, wait bool, res session.WaitResult) (session.WaitResult, bool) {
	res.Detail = s.Pending.String()
	if s.State != StateStarted || r.Harness != "claude" || (!wait && !s.stale()) {
		return res, false
	}
	limit := remotePollTimeout
	if !wait {
		limit = listPollTimeout
	}
	ready, err := svc.reportReady(ctx, r.ID, s, limit)
	switch {
	case ready:
		res.Outcome, res.Detail = session.OutcomeDone, ""
	case s.stale() && (err == nil || !wait): // a wait asks again after an error
		res.Outcome, res.Detail = session.OutcomeUnknown, settleStale(s, err)
	case err != nil:
		res.Detail = strings.TrimSpace(res.Detail + " GitHub cannot be read: " + err.Error())
	}
	return res, res.Outcome != ""
}

// settleStale says what is known of a send whose outcome stayed unknown for
// longer than PendingAge. askErr is why GitHub could not be asked.
func settleStale(s Session, askErr error) (detail string) {
	detail = s.Pending.String() + ". Its report is not on GitHub. Send the message again with delegate send, or stop the worker"
	if askErr != nil {
		detail = s.Pending.String() + ". GitHub cannot be read: " + askErr.Error()
	}
	return detail
}

// Result is what delegate result prints: the newest turn's reply, every earlier
// one, and what the run left on GitHub. Result is done, none, unknown, blocked or
// failed.
type Result struct {
	Run     string             `json:"run"`
	Name    string             `json:"name"`
	Turn    int                `json:"turn"`
	Result  string             `json:"result"`
	Detail  string             `json:"detail,omitempty"`
	Body    string             `json:"body"`
	Reports []Report           `json:"reports"`
	Commits []string           `json:"commits"`
	Branch  string             `json:"branch"`
	Missing bool               `json:"missing_branch"`
	Strays  []string           `json:"strays"`
	CI      *gitwatch.Snapshot `json:"ci,omitempty"`
}

// Result reads the run and collects its work, whatever the worker's state, and
// leaves the row open. A failure comes with what was collected.
func (svc *Service) Result(ctx context.Context, r delegationledger.Record) (Result, error) {
	look, _ := svc.Look(ctx, r, false)
	s, got, err := Gather(ctx, svc.Deps.Store, r.ID, r.Harness == "claude")
	if errors.Is(err, ErrPending) {
		err = nil // the result says none
	}
	out := Result{Run: r.ID, Name: r.Name, Turn: s.turn(), Result: "none", Detail: s.Pending.String(), Body: got.Body, Reports: got.Reports,
		Commits: got.Commits, Branch: got.Branch, Missing: got.Missing, Strays: got.Strays}
	switch {
	case look.Outcome == session.OutcomeGone:
		out.Result, out.Detail = "failed", look.Detail
	case look.Outcome == session.OutcomeBlocked:
		out.Result, out.Detail = "blocked", look.Detail
	case s.Body != "":
		out.Result = "done"
	case look.Outcome == session.OutcomeUnknown:
		out.Result, out.Detail = session.OutcomeUnknown, look.Detail
	}
	if out.Result == "failed" || out.Result == "blocked" {
		err = errors.Join(fmt.Errorf("cloud worker %s: %s", r.Name, out.Detail), err)
	}
	if r.WorkItem != "" && len(got.Commits) > 0 && svc.Link != nil {
		err = errors.Join(err, svc.Link(r.WorkItem, got.Commits))
	}
	if svc.GitHub != nil {
		ci, ciErr := gitwatch.BranchSnapshot(ctx, svc.GitHub, got.Branch, got.Head)
		out.CI, err = ci, errors.Join(err, ciErr)
	}
	return out, err
}

// Stopped is what Stop did, and what is left for the person.
type Stopped struct {
	Run    string `json:"run"`
	Name   string `json:"name"`
	Manual string `json:"manual"`
}

// Stop closes the run: it ends the local process, and releases the slot and the
// claims. It cannot end the vendor's session, so it says how.
func (svc *Service) Stop(ctx context.Context, r delegationledger.Record) (Stopped, error) {
	var s Session
	var halted bool
	var lookErr, haltErr error
	_, runErr := svc.Deps.Store.Run(r.ID)
	err := svc.locked(r.ID, func() error {
		if runErr != nil { // nothing to look at or to end
			return session.StopCloud(svc.Deps, r)
		}
		a := svc.adapter(r.Harness)
		s, lookErr = a.Look(ctx, r.ID)
		if s.SessionID != "" && r.LastWorkerSession() != s.SessionID {
			r.WorkerSessions = append(r.WorkerSessions, s.SessionID)
		}
		halted, haltErr = a.Halt(r.ID)
		return session.StopCloud(svc.Deps, r)
	})
	if err != nil {
		return Stopped{}, err
	}
	svc.disown(r.ID)
	manual := []string{fmt.Sprintf("Stop session %s by hand in %s at %s", s.SessionID, r.Harness, sessionPage(r.Harness, s))}
	if s.SessionID == "" {
		manual[0] = fmt.Sprintf("This computer knows no session of the run. Look for one in %s at %s", r.Harness, sessionPage(r.Harness, s))
	}
	if halted {
		manual = append(manual, "wipnote ended the local Codex process")
	}
	if haltErr != nil {
		manual = append(manual, fmt.Sprintf("End the local Codex process by hand: %v", haltErr))
	}
	if s.Pane != "" {
		manual = append(manual, "Check start pane "+s.Pane)
	}
	if lookErr != nil {
		manual = append(manual, lookErr.Error())
	}
	manual = append(manual, svc.openReports(ctx, r, s)...)
	return Stopped{Run: r.ID, Name: r.Name, Manual: strings.Join(manual, ". ")}, nil
}

func sessionPage(harness string, s Session) string {
	switch {
	case s.URL != "":
		return s.URL
	case harness == "claude":
		return "https://claude.ai/code"
	}
	return "https://chatgpt.com/codex"
}

// openReports names the reports that nobody collected. They stay public.
func (svc *Service) openReports(ctx context.Context, r delegationledger.Record, s Session) []string {
	if r.Harness != "claude" || s.State != StateStarted {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, remotePollTimeout)
	defer cancel()
	open, err := OpenReports(ctx, svc.Deps.Store, r.ID, s)
	if err != nil {
		return []string{"Look for report branches of this run on GitHub, which could not be read"}
	}
	if len(open) == 0 {
		return nil
	}
	return []string{"Run delegate result " + r.Name + " to collect and remove " + strings.Join(open, " and ")}
}
