package session

import (
	"context"
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// Row is one run as list prints it.
type Row struct {
	Run      string   `json:"run"`
	Mode     string   `json:"mode"`
	Name     string   `json:"name,omitempty"`
	Harness  string   `json:"harness"`
	Model    string   `json:"model,omitempty"`
	WorkItem string   `json:"work_item,omitempty"`
	Pane     string   `json:"pane,omitempty"`
	State    State    `json:"state"`
	Detail   string   `json:"detail,omitempty"`
	Sessions []string `json:"sessions,omitempty"`
	Open     bool     `json:"open"`
	Group    Group    `json:"group"`
	// CallerSession is the session that ran spawn or run. Worktree is a
	// --worktree worker's own checkout and Branch the branch it was created
	// on, not its current HEAD. Both come from the run folder, since the
	// ledger holds no host path, and show, open or closed, while that
	// checkout folder still exists. Started is RFC 3339 UTC. The luladoc
	// page reads these to nest a worker under its parent session
	// (feat-1d119fff).
	CallerSession string `json:"caller_session,omitempty"`
	Worktree      string `json:"worktree,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Started       string `json:"started,omitempty"`
}

// One-shot and ended runs carry these states (and StateFailed, StateGone:
// RunStateOf).
const (
	StateRunning State = "running"
	StateEnded   State = "ended"
)

// List returns the open runs (all runs with all) with readiness. For each
// open interactive run it also adopts a late agent (rename and pin) and moves
// bound sessions into the ledger's worker_sessions (Enrich). A run whose pane
// is gone goes through the worker-loss path: its row closes as gone and its
// sessions' claim episodes close as expired.
func List(ctx context.Context, d Deps, all bool) ([]Row, error) {
	recs, err := d.Ledger.ReadAll()
	if err != nil {
		return nil, err
	}
	var rows []Row
	for _, r := range recs {
		if !r.IsOpen() && !all {
			continue
		}
		rows = append(rows, listRow(ctx, d, r))
	}
	return rows, nil
}

func listRow(ctx context.Context, d Deps, r delegationledger.Record) Row {
	row := Row{Run: r.ID, Mode: r.Mode, Name: r.Name, Harness: r.Harness, Model: r.Model, WorkItem: r.WorkItem,
		Open: r.IsOpen(), CallerSession: r.CallerSession}
	if !r.Started.IsZero() {
		row.Started = r.Started.UTC().Format(time.RFC3339)
	}
	if !r.IsOpen() || r.Mode != delegationledger.ModeInteractive {
		row.State = RunStateOf(r.IsOpen(), r.Exit, r.EndReason)
		if !r.IsOpen() {
			row.Detail = r.EndReason
		}
	} else {
		workerRow(ctx, d, r, &row)
	}
	row.Sessions = ownSessions(d, r)
	row.Group, _ = GroupOf(row.State)
	row.Worktree, row.Branch = checkout(d, r.ID)
	return row
}

// checkout is the worktree and branch the run folder names, or neither
// once that worktree folder is gone. One rule for open and closed rows, so
// a stopped worker's kept checkout still lists and a row does not change
// between the call that finds its worker lost and the next.
func checkout(d Deps, run string) (worktree, branch string) {
	_, info, err := loadInfo(d.Store, run)
	if err != nil || info.Worktree == "" {
		return "", ""
	}
	if fi, err := os.Stat(info.Worktree); err != nil || !fi.IsDir() {
		return "", ""
	}
	return info.Worktree, info.Branch
}

// workerRow observes an open interactive worker and keeps what it saw in
// the run folder (writeObserved).
func workerRow(ctx context.Context, d Deps, r delegationledger.Record, row *Row) {
	rf, info, err := loadInfo(d.Store, r.ID)
	if err != nil {
		row.State, row.Detail = StateGone, err.Error()
		return
	}
	row.Pane = info.Pane
	foldContainer(d, rf, info)
	onInfoLoaded(info.Run)
	adoptAndSave(ctx, d, rf, &info)
	o, f := observe(ctx, d, rf, info)
	rd := Ready(o)
	row.State, row.Detail = rd.State, rd.Detail
	writeObserved(rf, rd)
	if len(f.sessions) > 0 {
		if _, err := d.Ledger.Enrich(r.ID, delegationledger.Enrichment{WorkerSessions: f.sessions}); err == nil {
			r.WorkerSessions = mergeSessions(r.WorkerSessions, f.sessions)
		}
	}
	if workerLost(o) {
		loseWorker(ctx, d, r, rf, info, o)
		row.Open = false
		if now, ok, err := d.Ledger.Get(r.ID); err == nil && ok && !now.IsOpen() && now.EndReason != delegationledger.EndGone {
			// Someone else ended the run between the look and the close.
			row.State, row.Detail = RunStateOf(false, now.Exit, now.EndReason), now.EndReason
		}
	}
}

func mergeSessions(have, add []string) []string {
	out := append([]string(nil), have...)
	seen := map[string]bool{}
	for _, s := range have {
		seen[s] = true
	}
	for _, s := range add {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
