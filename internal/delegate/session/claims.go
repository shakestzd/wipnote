package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// Claims (plan-28b4a7f6 slice 16, docs/design/delegate.md section 5). The
// worker claims its item through the normal `wipnote <kind> start` path, so
// this file only words the brief's first line, keeps one live worker per
// item, and closes a lost worker's episodes as expired. The family rule of
// the claim gate lives with the gate (cmd/wipnote/claim_ledger_delegate.go).

// ClaimLine is the first line of the brief and of every sent task: the
// worker's own claim of its item. Every task says it, because a worker spawned
// without a brief gets its first task by send, and a /clear ends the session
// whose claim the old task made. Saying it again is harmless: a repeat start
// by a session that holds the item renews its open episode.
func ClaimLine(workItem string) string {
	return fmt.Sprintf("First claim your work item: run `wipnote %s start %s`.\n", workitem.KindForID(workItem), workItem)
}

// rulesLine tells a lean worker its project rules were not loaded, so a task
// that depends on them can read them.
func rulesLine(info Info) string {
	if !info.Lean || info.Setup.ProjectRules || info.Place == PlaceContainer {
		return ""
	}
	return "This project's CLAUDE.md and rules are not loaded. Read them only if the task depends on project conventions.\n"
}

// WorkerRules is the rules block every worker reads before its task. The
// main package sets it from the embedded prompts/worker-rules.md, because an
// internal package cannot import cmd. A worker gets no CLAUDE.md or skills, so
// without this block it works with none of the shared rules (feat-0d9b57bc).
var WorkerRules string

// rulesBlock is WorkerRules followed by a blank line, or "" when unset.
func rulesBlock() string {
	if WorkerRules == "" {
		return ""
	}
	return strings.TrimSpace(WorkerRules) + "\n\n"
}

// gitRules tells a worker to keep item ids out of git where the project does.
func gitRules(info Info) string {
	dir := info.Cwd
	if info.ProjectDir != "" {
		dir = info.ProjectDir
	}
	if rules := gitlink.RulesFor(dir); dir != "" && rules != "" {
		return rules + "\n\n"
	}
	return ""
}

// TaskPreamble is what goes before a task's text, in the brief and in every
// sent task: the claim, the project-rules note, the worker rules, then the
// result preamble. A sent task repeats the rules because a /clear drops them.
func TaskPreamble(info Info, mailDir string) string {
	return ClaimLine(info.WorkItem) + rulesLine(info) + rulesBlock() + gitRules(info) + Preamble(info, mailDir)
}

// paneWindow bounds how long a spawn may take from opening its row to
// recording its pane; an open row with no pane older than that is lost.
const paneWindow = 5 * time.Minute

// checkLive refuses a spawn whose name, or whose work item, an open
// interactive row holds while its worker lives (one worker per item, v1). A
// lost worker (workerLost: pane gone, pane reused, or harness exited) is
// closed first and no longer counts; it is returned so the spawn can unplace
// it (checkLive runs under the project's workers lock and namesLock, so it
// must take neither). So is a row that never recorded a pane within
// paneWindow (its spawn died before placing). Running
// under namesLock (claimName) means two spawns cannot both pass for one item.
// One-shot rows never count: they do not claim.
func checkLive(ctx context.Context, d Deps, o SpawnOptions) ([]lostWorker, error) {
	open, ok := d.Ledger.ReadOpen()
	if !ok {
		return nil, errors.New("delegate: the delegations ledger cannot be read; nothing was spawned")
	}
	if open.CloudName(o.Name) {
		return nil, fmt.Errorf("%w: %s is a cloud worker", ErrLiveName, o.Name)
	}
	for _, r := range open.InteractiveForItem(o.WorkItem) {
		if r.Mode == delegationledger.ModeCloud && !o.parallel() {
			return nil, fmt.Errorf("%w: %s is held by cloud worker %s", ErrLiveWorker, o.WorkItem, r.Name)
		}
	}
	var lost []lostWorker
	for _, r := range open.Interactive() {
		sameName, sameItem := r.Name == o.Name, r.WorkItem == o.WorkItem && !o.parallel() // own checkouts may share an item
		if !sameName && !sameItem {
			continue
		}
		rf, info, err := loadInfo(d.Store, r.ID)
		if err == nil && info.Pane != "" {
			if ob, _ := observe(ctx, d, rf, info); workerLost(ob) {
				closeLostLocked(d, r, rf)
				lost = append(lost, lostWorker{info, ob})
				continue
			}
		} else if d.now().Sub(r.Started) > paneWindow { // never placed: its spawn died
			closeLostLocked(d, r, rf)
			continue
		}
		if sameName {
			return lost, fmt.Errorf("%w: %s is run %s", ErrLiveName, o.Name, r.ID)
		}
		return lost, fmt.Errorf("%w: %s is held by worker %s (run %s); stop it first, one worker per item", ErrLiveWorker, o.WorkItem, r.Name, r.ID)
	}
	return lost, nil
}

// closeLost closes the row as gone and, only when this call closed it,
// finishes the run folder (so readers stop waiting for an exit and the sweep
// can age it out) and closes as expired the episodes of each of the worker's
// sessions, only that session's. A row someone else closed first (a stop
// always wins) is left as it is. The orchestrator's episode is never touched.
func closeLost(d Deps, r delegationledger.Record, rf *runstore.RunFolder) {
	defer lockNames(d.Store)()
	closeLostLocked(d, r, rf)
}

// closeLostLocked is closeLost for a caller that holds namesLock (checkLive).
func closeLostLocked(d Deps, r delegationledger.Record, rf *runstore.RunFolder) {
	closed, err := closeRowAndClaimsLocked(d, r, rf, delegationledger.EndGone, nil, claimledger.OutcomeExpired)
	if err == nil && closed && rf != nil {
		_ = rf.Finish(1, d.now())
	}
}

// closeRowAndClaims closes the row and, only when this call closed it, the
// worker's episodes with outcome ("" leaves them to the harness's SessionEnd).
// Both happen under namesLock. A resume opens its row under that lock and needs
// the old row closed, so its worker starts only after the old claims ended.
// Without the lock a resume could land between the two, and this close would
// end the claim of the resumed worker, which has the same session id
// (bug-d0c4cc4e). Comparing start times would not do: the resumed worker reuses
// an episode that is still open.
func closeRowAndClaims(d Deps, r delegationledger.Record, rf *runstore.RunFolder, reason string, exit *int, outcome claimledger.Outcome) (bool, error) {
	defer lockNames(d.Store)()
	return closeRowAndClaimsLocked(d, r, rf, reason, exit, outcome)
}

func closeRowAndClaimsLocked(d Deps, r delegationledger.Record, rf *runstore.RunFolder, reason string, exit *int, outcome claimledger.Outcome) (bool, error) {
	closed, err := closeWorkerRowAs(d, r.ID, reason, exit)
	if err == nil && closed && outcome != "" {
		closeWorkerClaims(d, r, rf, outcome)
	}
	return closed, err
}

// closeWorkerClaims closes with outcome the episodes of every session the run
// used: those in worker_sessions and those bound in events that no list has
// moved into the ledger yet (the worker claims before that). A nested
// session's episodes are left alone, also when an older wipnote put its id in
// worker_sessions.
func closeWorkerClaims(d Deps, r delegationledger.Record, rf *runstore.RunFolder, outcome claimledger.Outcome) {
	if d.CloseClaims == nil && d.Claims == nil {
		return
	}
	sessions := r.ClaimSessions()
	if rf != nil {
		sessions = readRun(rf, infoOf(rf, r)).sessions(sessions)
	}
	for _, sid := range sessions {
		if d.CloseClaims != nil {
			d.CloseClaims(sid, outcome)
			continue
		}
		_, _ = d.Claims.CloseAllForSession(sid, sid, outcome, d.now())
	}
}

// ReserveCloud shares the name lock with local spawns, without allocating a pane.
func ReserveCloud(d Deps, row delegationledger.Record, check func([]delegationledger.Record, string) error) error {
	defer lockNames(d.Store)()
	rows, err := d.Ledger.ReadAll()
	if err != nil {
		return err
	}
	if err := check(rows, row.Name); err != nil {
		return err
	}
	if d.Claims != nil && row.WorkItem != "" {
		family := map[string]bool{}
		// Cloud siblings have separate checkouts. A standalone CLI has no caller ID.
		for _, other := range rows {
			if other.IsOpen() && other.Mode == delegationledger.ModeCloud && slices.Equal(other.Callers(), row.Callers()) {
				family[other.ID] = true
			}
		}
		if row.CallerSession != "" {
			family[row.CallerSession] = true
		}
		_, _, err = d.Claims.Open(row.ID, claimledger.Episode{
			WorkItemID: row.WorkItem, SessionID: row.ID, RootSessionID: row.ID,
			AgentID: "__root__", StartedAt: d.now(),
		}, claimledger.Sharing{Delegates: family})
		if err != nil {
			return err
		}
	}
	_, err = d.Ledger.Open(row)
	if err != nil {
		closeWorkerClaims(d, row, nil, claimledger.OutcomeAbandoned)
	}
	return err
}

// EndCloud finishes a command-owned cloud run under the same lock as stop.
func EndCloud(d Deps, row delegationledger.Record, reason string, code int) error {
	outcome := claimledger.OutcomeReleased
	if reason == delegationledger.EndGone {
		outcome = claimledger.OutcomeExpired
	}
	_, err := closeRowAndClaims(d, row, nil, reason, &code, outcome)
	return err
}

// StopCloud releases the local reservation even when the vendor needs a manual stop.
func StopCloud(d Deps, r delegationledger.Record) error {
	_, err := closeRowAndClaims(d, r, nil, delegationledger.EndStop, nil, claimledger.OutcomeAbandoned)
	return err
}
