package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

type cloudService struct{ d session.Deps }

func cloudRoom(rows []delegationledger.Record, name string) error {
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
	if n >= 6 {
		return errors.New("delegate: at cloud cap of six. Collect a finished worker with delegate result")
	}
	return nil
}

func cloudAdapter(d session.Deps, harness string) cloud.Adapter {
	if harness == "claude" {
		return &cloud.Claude{Store: d.Store, Herdr: d.Herdr}
	}
	return &cloud.Codex{Store: d.Store}
}

func (svc cloudService) look(ctx context.Context, r delegationledger.Record, wait bool) (session.WaitResult, bool) {
	d := svc.d
	res := session.WaitResult{Name: r.Name, Run: r.ID}
	s, err := cloudAdapter(d, r.Harness).Look(ctx, r.ID)
	if err == nil && s.SessionID != "" && r.LastWorkerSession() != s.SessionID {
		_, err = d.Ledger.Enrich(r.ID, delegationledger.Enrichment{WorkerSessions: []string{s.SessionID}})
	}
	if wait && err == nil && s.State == cloud.StateStarted && r.Harness == "claude" && s.Body == "" {
		var ready bool
		ready, err = cloud.ReportReady(ctx, d.Store, r.ID, s)
		if ready && err == nil {
			res.Outcome = session.OutcomeDone
			return res, true
		}
	}
	switch {
	case err != nil:
		res.Outcome, res.Detail = session.OutcomeBlocked, err.Error()
	case s.State == cloud.StateFailed:
		res.Outcome, res.Detail = session.OutcomeGone, s.Reason.String()
		if err := svc.end(r.ID, 1); err != nil {
			res.Detail += " " + err.Error()
		}
	case s.State == cloud.StateWaiting:
		res.Outcome, res.Detail = session.OutcomeBlocked, s.Reason.String()
	case s.Body != "":
		res.Outcome, res.Detail = session.OutcomeDone, s.Body
	default:
		return res, false
	}
	return res, true
}

func (svc cloudService) result(ctx context.Context, r delegationledger.Record) (any, error) {
	d := svc.d
	res, done := svc.look(ctx, r, true)
	if !done {
		return map[string]string{"result": "none"}, nil
	}
	if res.Outcome != session.OutcomeDone {
		return nil, errors.New(res.Detail)
	}
	s, err := svc.reply(ctx, r)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(d.Store.Root())
	root := paths.CodeRoot(filepath.Dir(dir))
	out, err := cloud.Collect(ctx, root, r.ID, s, false)
	if err != nil {
		return nil, err
	}
	if r.WorkItem != "" && len(out.Commits) > 0 {
		if err = linkCloudCommits(dir, root, r.WorkItem, out.Commits); err != nil {
			return nil, err
		}
	}
	ci, err := gitwatch.BranchSnapshot(ctx, delegateGHRunner(root), out.Branch, out.Head)
	if err != nil {
		return nil, err
	}
	if err = svc.end(r.ID, 0); err != nil {
		return nil, err
	}
	return map[string]any{"run": r.ID, "name": r.Name, "result": "done", "body": out.Body, "commits": out.Commits, "branch": out.Branch, "missing_branch": out.Missing, "strays": out.Strays, "ci": ci}, nil
}

func linkCloudCommits(dir, root, id string, commits []string) error {
	p, err := workitem.Open(dir, "claude-code")
	if err != nil {
		return err
	}
	defer p.Close()
	node, err := htmlparse.ParseFile(workitem.NodePath(dir, id))
	if err != nil {
		return err
	}
	col := resolveCollection(p, id)
	if col == nil {
		return fmt.Errorf("unknown item %s", id)
	}
	for _, sha := range commits {
		if _, _, _, err = writeCommitEdge(col, node, id, root, sha); err != nil {
			return err
		}
	}
	return nil
}

func (svc cloudService) find(name string) (delegationledger.Record, bool, error) {
	rows, err := svc.d.Ledger.ReadAll()
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Name == name {
			return r, r.Mode == delegationledger.ModeCloud, err
		}
	}
	return delegationledger.Record{}, false, err
}

func (svc cloudService) start(ctx context.Context, r delegationledger.Record, req cloud.StartRequest) (cloud.Session, error) {
	if err := session.ReserveCloud(svc.d, r, cloudRoom); err != nil {
		return cloud.Session{}, err
	}
	s, err := cloudAdapter(svc.d, r.Harness).Start(ctx, req)
	if err == nil && s.State == cloud.StateFailed {
		err = errors.New(s.Reason.String())
	}
	if err != nil {
		return s, errors.Join(err, svc.end(r.ID, 1))
	}
	return s, nil
}

func (svc cloudService) end(id string, code int) error {
	_, err := svc.d.Ledger.CloseIfOpen(id, delegationledger.CloseInfo{Exit: &code, Reason: delegationledger.EndExit})
	return err
}

func (svc cloudService) reply(ctx context.Context, r delegationledger.Record) (cloud.Session, error) {
	if r.Harness == "claude" {
		return cloud.Receive(ctx, svc.d.Store, r.ID)
	}
	return cloudAdapter(svc.d, r.Harness).Look(ctx, r.ID)
}

func (svc cloudService) await(ctx context.Context, r delegationledger.Record) (string, error) {
	res, err := session.Wait(ctx, svc.d, r.Name, session.WaitOptions{Timeout: session.DefaultWatchTimeout})
	if err != nil {
		return "", err
	}
	if res.Outcome != session.OutcomeDone {
		return "", fmt.Errorf("cloud worker %s: %s %s", r.Name, res.Outcome, res.Detail)
	}
	s, err := svc.reply(ctx, r)
	return s.Body, err
}

func (svc cloudService) send(ctx context.Context, r delegationledger.Record, text string) error {
	if !r.IsOpen() {
		return fmt.Errorf("cloud worker %s is closed", r.Name)
	}
	if _, err := cloudEnvironment(filepath.Dir(svc.d.Store.Root()), r.Harness); err != nil {
		return err
	}
	a := cloudAdapter(svc.d, r.Harness)
	if _, err := a.Look(ctx, r.ID); err != nil {
		return err
	}
	return a.FollowUp(ctx, r.ID, text)
}

func (svc cloudService) stop(ctx context.Context, r delegationledger.Record) (any, error) {
	s, lookErr := cloudAdapter(svc.d, r.Harness).Look(ctx, r.ID)
	if s.SessionID != "" && r.LastWorkerSession() != s.SessionID {
		r.WorkerSessions = append(r.WorkerSessions, s.SessionID)
	}
	if err := session.StopCloud(svc.d, r); err != nil {
		return nil, err
	}
	if s.URL == "" {
		s.URL = map[string]string{"codex": "https://chatgpt.com/codex", "claude": "https://claude.ai/code"}[r.Harness]
	}
	message := fmt.Sprintf("Stop session %s by hand in %s at %s", s.SessionID, r.Harness, s.URL)
	if s.Pane != "" {
		message += ". Check start pane " + s.Pane
	}
	if lookErr != nil {
		message += ". " + lookErr.Error()
	}
	return map[string]string{"run": r.ID, "name": r.Name, "manual": message}, nil
}
