package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Needs is the list of what one pull request needs.
// Available and Reason mean what they mean on a Snapshot. Complete is false
// when a part could not be read, or GitHub is still computing it: then an
// empty list does not say that nothing is needed, and a Version may be empty.
// ChecksPending counts the checks that still run and may add a finding.
// Notes say what is missing and why.
type Needs struct {
	Available     bool      `json:"available"`
	Reason        string    `json:"reason,omitempty"`
	PR            *PR       `json:"pr,omitempty"`
	Complete      bool      `json:"complete"`
	ChecksPending int       `json:"checks_pending"`
	Findings      []Finding `json:"findings"`
	Notes         []string  `json:"notes,omitempty"`

	// For pr follow, and not printed: the head commit that the list describes.
	Head string `json:"-"`
}

// BuildNeeds resolves arg to a PR (see ResolvePR) and lists what it needs. It
// changes nothing on GitHub. As in BuildSnapshot, only a cancelled or expired
// ctx is an error.
func BuildNeeds(ctx context.Context, r Runner, arg string) (*Needs, error) {
	n := &Needs{Available: true, Findings: []Finding{}}
	if err := n.read(ctx, r, arg); err != nil {
		n.Available, n.Reason = errors.Is(err, ErrNoPR), err.Error()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return n, nil
}

// read fills n. An error means that there is no pull request to list for; a
// part that is missing is a note instead.
func (n *Needs) read(ctx context.Context, r Runner, arg string) error {
	number, err := ResolvePR(ctx, r, arg)
	if err != nil {
		return err
	}
	pr, err := FetchPR(ctx, r, number)
	if err != nil {
		return err
	}
	repo, err := repoFromURL(pr.URL)
	if err != nil {
		return err
	}
	n.PR, n.Complete = pr, true
	if pr.State != "OPEN" {
		n.Notes = append(n.Notes, fmt.Sprintf("the pull request is %s, so it needs nothing", pr.State))
		return nil
	}
	list := *n
	if moved := list.fill(ctx, newTrust(r, repo)); moved {
		list = *n
		list.fill(ctx, newTrust(r, repo))
	}
	*n = list
	return nil
}

// fill lists what n.PR needs, for one head commit. It reports whether
// somebody pushed meanwhile. Then its parts can be of two commits, so it lists
// nothing, or it leaves out the checks of another commit; a note says which.
func (n *Needs) fill(ctx context.Context, tr *trust) (moved bool) {
	head, left, err := readHead(ctx, tr.r, tr.repo, n.PR.Number)
	if err != nil {
		n.miss("merge state and checks: " + err.Error())
	}
	if left > 0 {
		n.miss(fmt.Sprintf("%s left out: GitHub does not report them for the head commit %s", plural(left, "check"), head.oid))
	}
	n.Head = head.oid
	n.addMergeState(head)
	n.addChecks(ctx, tr.r, tr.repo, head)
	n.addThreads(ctx, tr)
	if head.oid == "" {
		return false // not read, and noted
	}
	now, err := readHeadOID(ctx, tr.r, n.PR.Number)
	switch {
	case err != nil:
		n.miss("head commit not read again: " + err.Error())
	case now != head.oid:
		n.Findings, n.ChecksPending, n.Notes = []Finding{}, 0, nil
		n.miss(fmt.Sprintf("somebody pushed during the read, so nothing is listed: the head was %s and is now %s", head.oid, now))
		return true
	}
	return left > 0
}

// miss notes a part that was not read whole, which makes the list incomplete.
func (n *Needs) miss(why string) {
	n.Complete = false
	n.Notes = append(n.Notes, "not complete: "+why)
}

// addMergeState adds a conflict with the base. The fix is a new head commit,
// so that is the version. A branch that is only out of date is a note, since
// GitHub does not say that it needs anything.
func (n *Needs) addMergeState(head headState) {
	rv, base := head.merge, BaseName(n.PR)
	switch {
	case rv == nil: // not read, and noted
	case rv.Mergeable == MergeableComputing || rv.MergeState == "" || rv.MergeState == "UNKNOWN": // never a conflict
		n.miss("GitHub is still computing the merge state with " + base)
	case rv.Mergeable == "CONFLICTING" || rv.MergeState == "DIRTY":
		n.Findings = append(n.Findings, Finding{ID: FindingConflict, Kind: FindingConflict, Version: head.oid,
			Title: "conflict with " + base, Trusted: true, Link: n.PR.URL})
	case rv.MergeState == "BEHIND":
		n.Notes = append(n.Notes, "GitHub reports that the branch is out of date with "+base)
	}
}

// addChecks adds each failed or cancelled check once, also when two events
// ran it. The version is the head, the commit GitHub reports each of them for,
// and not the run: a fix answers a failure of that commit, its push starts all
// checks again, and a rerun would only throw a good fix away.
func (n *Needs) addChecks(ctx context.Context, r Runner, repo repoRef, head headState) {
	n.ChecksPending = countChecks(head.checks).Pending
	seen := map[checkKey]bool{}
	for _, c := range head.checks {
		if (c.Bucket != BucketFail && c.Bucket != BucketCancel) || seen[c.key()] {
			continue
		}
		seen[c.key()] = true
		n.Findings = append(n.Findings, Finding{
			ID: checkID(c.key()), Kind: FindingCheck, Version: head.oid, Title: checkTitle(c), Trusted: true,
			Text: checkLog(ctx, r, repo, c.Link), Link: c.Link,
		})
	}
}

// checkID writes k as a finding's id. Both parts are escaped, so two checks
// never share one.
func checkID(k checkKey) string {
	return FindingCheck + ":" + url.PathEscape(k.Workflow) + "/" + url.PathEscape(k.Name)
}

func checkTitle(c Check) string {
	name, how := c.Name, "failed"
	if c.Workflow != "" {
		name = c.Workflow + " / " + c.Name
	}
	if c.Bucket == BucketCancel {
		how = "cancelled"
	}
	return oneLine(name) + " " + how
}

// oneLine joins the words of s, which comes from the pull request, so that a
// title cannot start a line of its own.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
