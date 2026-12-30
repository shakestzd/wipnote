package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/propen"
	"github.com/shakestzd/wipnote/internal/prready"
)

// prReviewTimeout ends a reviewer that hangs.
const prReviewTimeout = 30 * time.Minute

// review gets a new review of the branch, prints it and keeps the verdict on
// the item. An answer with no clear verdict, or a verdict that could not be
// kept, is an error.
func (p *prOpen) review(ctx context.Context, reviewers []string, pr *gitwatch.OpenPR, item string) (propen.Record, error) {
	rec := propen.Record{Number: pr.Number, URL: pr.URL, Base: p.branch.BaseName, Commit: p.branch.Head, Tree: p.branch.Tree}
	ticket, err := ticketOf(item)
	if err != nil {
		return rec, err
	}
	var answer string
	if rec.Reviewer, rec.Run, answer, err = p.ask(ctx, reviewers, ticket); err != nil {
		return rec, err
	}
	verdict, unclear := propen.ReadVerdict(answer)
	if unclear != nil {
		fmt.Fprintf(p.out, "Review by %s:\n\n%s\n\n", rec.Reviewer, strings.TrimSpace(answer))
		return rec, unclear
	}
	rec.Verdict = verdict
	p.print(rec, answer)
	if err := prready.Unchanged(ctx, p.r, p.branch.Head); err != nil {
		return rec, fmt.Errorf("the files changed during the review, so it does not count: %w", err)
	}
	kind := "failed"
	if verdict.Pass() {
		kind = "verified"
	}
	if err := addNote(item, kind, rec.String(), false); err != nil {
		return rec, fmt.Errorf("the review is not kept on %s, so it does not count: %w", item, err)
	}
	return rec, nil
}

// ticketOf is the item as the brief lets a reviewer see it: what was asked
// for. The notes stay out, because they hold the author's findings.
func ticketOf(item string) (ticket string, err error) {
	err = withNoteItem(item, func(c *workitem.Collection, id string) error {
		n, err := c.Get(id)
		if err != nil {
			return err
		}
		ticket = strings.TrimSpace(n.Title + "\n\n" + stripHTMLTags(n.Content))
		return nil
	})
	return ticket, err
}

// ask runs each reviewer in turn until one finishes, and returns its answer.
func (p *prOpen) ask(ctx context.Context, reviewers []string, ticket string) (reviewer, run, answer string, err error) {
	dir, err := os.MkdirTemp("", "wipnote-review-")
	if err != nil {
		return "", "", "", err
	}
	defer os.RemoveAll(dir)
	prompt, err := propen.WriteReview(dir, propen.Inputs{Branch: p.branch, Title: p.title, Body: p.body, Ticket: ticket, Notices: p.notices})
	if err != nil {
		return "", "", "", err
	}
	for _, name := range reviewers {
		var flags []string
		if name == "claude" {
			flags = supportedClaudeLeanFlags(ctx) // no hooks, plugins or saved session
		}
		fmt.Fprintf(p.out, "Principal review by %s started. It can take some minutes.\n", name)
		run, answer, err = p.runReviewer(ctx, propen.ReviewArgv(name, dir, prompt, flags))
		if err == nil {
			return name, run, answer, nil
		}
		fmt.Fprintf(p.out, "%s did not finish the review: %v\n", name, err)
		if ctx.Err() != nil {
			break
		}
	}
	return "", "", "", errors.New("no reviewer finished")
}

// runReviewer runs argv as a recorded one-shot delegation and returns its run
// id and the tool's answer. It leaves out the host's opt-in to Codex without a
// sandbox: a review that could write is refused.
func (p *prOpen) runReviewer(ctx context.Context, argv []string) (run, answer string, err error) {
	store, err := runstore.New(p.owner)
	if err != nil {
		return "", "", err
	}
	sandbox := codexSandboxOptions(p.owner, false).SandboxOptions
	sandbox.OptIn = nil
	ctx, cancel := context.WithTimeout(ctx, prReviewTimeout)
	defer cancel()
	defer quietHooks()()
	res, err := oneshot.Run(ctx, oneshot.Options{
		Argv: argv, Label: "principal review", CallerSession: hooks.EnvSessionID(""), NoPane: true, Cwd: p.top, Root: p.owner,
		Sandbox: sandbox, Settings: oneshot.LoadSettings(p.owner, p.out), Store: store,
		Ledger: delegationledger.NewStore(filepath.Join(p.owner, ".wipnote")), Stdout: io.Discard, Stderr: p.out,
	})
	if err != nil {
		return "", "", err
	}
	if res.Exit != 0 {
		return "", "", fmt.Errorf("exit %d, run %s in %s", res.Exit, res.RunID, store.Root())
	}
	answer, err = p.report(res.RunID)
	return res.RunID, answer, err
}

// quietHooks keeps wipnote's own hooks out of the tools started from here,
// because they would tell the reviewer about the author's work item and notes.
// The result takes it back.
func quietHooks() func() {
	old, had := os.LookupEnv(headlessHookEnv)
	os.Setenv(headlessHookEnv, "1")
	return func() {
		if had {
			os.Setenv(headlessHookEnv, old)
		} else {
			os.Unsetenv(headlessHookEnv)
		}
	}
}

// report is the answer that a delegation run keeps.
func (p *prOpen) report(id string) (string, error) {
	store, err := runstore.New(p.owner)
	if err != nil {
		return "", err
	}
	run, err := store.Run(id)
	if err != nil {
		return "", err
	}
	data, _, err := run.ReadFrom(runstore.FileLastMD, 0)
	return string(data), err
}
