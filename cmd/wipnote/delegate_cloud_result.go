package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/spf13/cobra"
)

func lookCloud(ctx context.Context, d session.Deps, r delegationledger.Record) (session.WaitResult, bool) {
	res := session.WaitResult{Name: r.Name, Run: r.ID}
	s, err := cloudAdapter(d, r.Harness).Look(ctx, r.ID)
	if err == nil && s.SessionID != "" && r.LastWorkerSession() != s.SessionID {
		_, err = d.Ledger.Enrich(r.ID, delegationledger.Enrichment{WorkerSessions: []string{s.SessionID}})
	}
	if err == nil && s.State == cloud.StateStarted && r.Harness == "claude" && s.Body == "" {
		s, err = cloud.Receive(ctx, d.Store, r.ID)
		if errors.Is(err, cloud.ErrPending) {
			return res, false
		}
	}
	switch {
	case err != nil:
		res.Outcome, res.Detail = session.OutcomeBlocked, err.Error()
	case s.State == cloud.StateFailed:
		res.Outcome, res.Detail = session.OutcomeGone, s.Reason.String()
		if err := endCloud(d, r.ID, 1); err != nil {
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

func cloudVerb(cmd *cobra.Command, d session.Deps, verb, name, text string) (bool, error) {
	rows, err := d.Ledger.ReadAll()
	if err != nil {
		return false, err
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Name != name {
			continue
		}
		if r.Mode != delegationledger.ModeCloud {
			return false, nil
		}
		a := cloudAdapter(d, r.Harness)
		s, err := a.Look(cmd.Context(), r.ID)
		if err != nil {
			return true, err
		}
		switch verb {
		case "stop":
			return true, fmt.Errorf("stop session %s by hand in %s at %s (start pane %s)", s.SessionID, r.Harness, s.URL, s.Pane)
		case "send":
			if err := a.FollowUp(cmd.Context(), r.ID, text); err != nil {
				return true, err
			}
			return true, writeJSON(cmd.OutOrStdout(), map[string]string{"run": r.ID, "name": name, "status": "sent"})
		default:
			return true, cloudResult(cmd, d, r)
		}
	}
	return false, nil
}

func cloudResult(cmd *cobra.Command, d session.Deps, r delegationledger.Record) error {
	ctx := cmd.Context()
	res, done := lookCloud(ctx, d, r)
	if !done {
		return writeJSON(cmd.OutOrStdout(), map[string]string{"result": "none"})
	}
	if res.Outcome != session.OutcomeDone {
		return errors.New(res.Detail)
	}
	s, err := cloudAdapter(d, r.Harness).Look(ctx, r.ID)
	if err != nil {
		return err
	}
	dir := filepath.Dir(d.Store.Root())
	root := paths.CodeRoot(filepath.Dir(dir))
	out, err := cloud.Collect(ctx, root, r.ID, s, false)
	if err != nil {
		return err
	}
	if r.WorkItem != "" && len(out.Commits) > 0 {
		if err = linkCloudCommits(dir, root, r.WorkItem, out.Commits); err != nil {
			return err
		}
	}
	ci, err := gitwatch.BuildSnapshot(ctx, delegateGHRunner(root), out.Branch, time.Now)
	if err != nil {
		return err
	}
	if err = endCloud(d, r.ID, 0); err != nil {
		return err
	}
	return writeJSON(cmd.OutOrStdout(), map[string]any{"run": r.ID, "name": r.Name, "result": "done", "body": out.Body, "commits": out.Commits, "branch": out.Branch, "missing_branch": out.Missing, "strays": out.Strays, "ci": ci})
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
