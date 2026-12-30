// Package prfollow follows one pull request until it is ready, merged or
// closed. It sends each new finding to a worker, checks what the worker
// committed and pushes it.
//
// decide (machine.go) picks the next move from plain values. Follow carries it
// out through the interfaces in this file. Gate lists every gh and git command
// the follow may run, and a Check only reads the clone.
package prfollow

import (
	"context"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// PullRequest is what the follow needs to know about the pull request itself.
type PullRequest struct {
	Number       int
	State        string // OPEN, MERGED or CLOSED
	Branch, Base string
	Default      string // the default branch
	Head         string // the newest commit on GitHub
	Keep         string // why no commit of it may change, as a person reviewed it; empty: a fix may fold
	Pending      int    // how many of them still run

	// Complete is false when a part could not be read, or the head moved during
	// the read. Then the findings do not say what is needed. Notes say why.
	Complete bool
	Notes    string
}

// Source reads the pull request and what it needs.
type Source interface {
	Read(ctx context.Context) (PullRequest, []gitwatch.Finding, error)
}

// Check lists the reasons not to push commit: what is wrong in the commits that
// base lacks, and was not in those up to head, the pull request's newest commit.
// It judges by these ids and never by HEAD.
type Check interface {
	Reasons(ctx context.Context, base, head, commit string) ([]string, error)
	// Empty says whether commit changes nothing: neither of base nor of where both
	// started, wipnote's store aside.
	Empty(ctx context.Context, base, commit string) (bool, error)
}

// Task is one worker's work. Session is empty for a new worker, else the
// session to resume.
type Task struct {
	Brief   string
	Session string
}

// Answer is how a worker ended: Fixed, Wrong, or an empty verdict when it
// named none. Session is what a next attempt resumes.
type Answer struct {
	Verdict string
	Reason  string
	Session string
}

// Worker runs one worker to its end, in the worktree of the follow's Git.
type Worker interface {
	Run(ctx context.Context, task Task) (Answer, error)
}

// Log keeps the state between two starts.
type Log interface {
	Entries() ([]Entry, error)
	Append(Entry) error
}
