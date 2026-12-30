package gitwatch

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
)

// addThreads adds each open review thread with all its comments.
func (n *Needs) addThreads(ctx context.Context, tr *trust) {
	threads, err := readOpenThreads(ctx, tr.r, tr.repo, n.PR.Number)
	if err != nil {
		n.miss("review threads: " + err.Error())
	}
	for _, t := range threads {
		if err := readComments(ctx, tr.r, tr.repo, &t); err != nil {
			n.miss(fmt.Sprintf("comments of review thread %s: %v", t.ID, err))
		}
		n.Findings = append(n.Findings, threadFinding(ctx, tr, t))
	}
	// The comment left out can be a maintainer's who took the request back.
	for _, why := range tr.unread {
		n.miss(why)
	}
}

// threadFinding turns t into a finding that is trusted when its first
// comment is. The version is the last comment and a hash of all that count, so
// an edit is new too. The text and the version of a trusted thread come from trusted
// comments only, so nobody else can add to what a worker reads or start it
// again. An untrusted thread waits for the person, with everything in it.
func threadFinding(ctx context.Context, tr *trust, t rawThread) Finding {
	f := Finding{ID: FindingThread + ":" + t.ID, Kind: FindingThread, Path: t.Path, Line: t.Line}
	comments, left := t.Comments.Nodes, 0
	if len(comments) > 0 {
		f.Author, f.Link = authorName(comments[0].Author), comments[0].URL
		f.Trusted = tr.trusts(ctx, comments[0].Author)
	}
	var parts []string
	last := ""
	for _, c := range comments {
		if f.Trusted && !tr.trusts(ctx, c.Author) {
			left++
			continue
		}
		last = c.ID
		parts = append(parts, authorName(c.Author)+":\n"+strings.TrimSpace(c.Body))
	}
	f.Version = fmt.Sprintf("%s.%x", last, sha256.Sum256([]byte(strings.Join(parts, "\n\n"))))[:len(last)+13]
	if left > 0 {
		parts = append(parts, fmt.Sprintf("(%s by others left out)", plural(left, "comment")))
	}
	f.Text = strings.Join(parts, "\n\n")
	f.Title = threadTitle(f)
	return f
}

func threadTitle(f Finding) string {
	place := oneLine(f.Path)
	if f.Line > 0 {
		place = fmt.Sprintf("%s:%d", place, f.Line)
	}
	return fmt.Sprintf("open review thread by %s on %s", oneLine(f.Author), place)
}

// authorName is a's login; GitHub shows a deleted account as ghost.
func authorName(a *rawAuthor) string {
	if a == nil {
		return "ghost"
	}
	return a.Login
}
