package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// linkFields is the --json field list of both PR list lookups. url is asked
// for too, so the gate's review read needs no extra gh pr view.
const linkFields = "number,title,headRefName,state,updatedAt,url,isCrossRepository"

// LinkTimeout caps the gate's whole work-item PR lookup.
const LinkTimeout = 10 * time.Second

// ShowTimeout caps the show line's lookup; show is read often, so it is
// shorter than the gate's.
const ShowTimeout = 5 * time.Second

// LinkedPR is a pull request found for a work item.
type LinkedPR struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Branch    string    `json:"headRefName"`
	State     string    `json:"state"`
	URL       string    `json:"url"`
	UpdatedAt time.Time `json:"updatedAt"`
	Fork      bool      `json:"isCrossRepository"`
}

// ItemLink is a work item and the branches that the store records for it, the
// newest last. A project may keep item ids out of GitHub, so a lookup never
// sends ID there when it has a branch.
type ItemLink struct {
	ID       string
	Branches []string
}

// FindPRForWorkItem finds the item's pull request. A recorded branch decides:
// its open pull request, else the newest recorded branch that ever had one.
// Then come pull requests that name the id in the title or head branch. For
// an item with no recorded branch that is also a title search on GitHub, over
// all states. The most recently updated match wins and none is ErrNoPR.
func FindPRForWorkItem(ctx context.Context, r Runner, link ItemLink) (*LinkedPR, error) {
	var named, open []LinkedPR
	if len(link.Branches) == 0 {
		err := ghJSON(ctx, r, &named, "pr", "list", "--state", "all",
			"--search", link.ID+" in:title", "--json", linkFields, "--limit", "20")
		if err != nil {
			return nil, err
		}
	}
	openErr := ghJSON(ctx, r, &open, "pr", "list", "--state", "open", "--json", linkFields, "--limit", "100")
	if openErr != nil && (ctx.Err() != nil || errors.Is(openErr, ErrNotAvailable)) {
		return nil, openErr
	}
	recorded := func(p LinkedPR) bool { return !p.Fork && slices.Contains(link.Branches, p.Branch) }
	if pr := newest(open, recorded); pr != nil {
		return pr, nil
	}
	// The first page can miss a branch. Check every recorded head for an
	// open PR before considering the history of a reused branch.
	for _, state := range []string{"open", "all"} {
		for _, branch := range slices.Backward(link.Branches) {
			if strings.Contains(branch, link.ID) {
				continue // asking for this name would send the id
			}
			var rows []LinkedPR
			if err := ghJSON(ctx, r, &rows, "pr", "list", "--state", state, "--head="+branch, "--json", linkFields, "--limit", "20"); err != nil {
				return nil, err
			}
			if pr := newest(rows, recorded); pr != nil {
				return pr, nil
			}
		}
	}
	// A search hit matches on tokens, so the id is looked for again.
	if pr := newest(append(named, open...), func(p LinkedPR) bool {
		return strings.Contains(p.Title, link.ID) || strings.Contains(p.Branch, link.ID)
	}); pr != nil {
		return pr, nil
	}
	if openErr != nil {
		return nil, openErr
	}
	return nil, ErrNoPR
}

// newest is the most recently updated row that keep accepts, or nil.
func newest(rows []LinkedPR, keep func(LinkedPR) bool) *LinkedPR {
	var found *LinkedPR
	for i, p := range rows {
		if keep(p) && (found == nil || p.UpdatedAt.After(found.UpdatedAt)) {
			found = &rows[i]
		}
	}
	return found
}

// BuildSnapshotForWorkItem resolves an item to its linked PR, then builds the
// usual snapshot for it. No linked PR is a snapshot with that reason; gh
// missing or failing is a not-available snapshot. Only a cancelled or
// expired ctx is an error.
func BuildSnapshotForWorkItem(ctx context.Context, r Runner, link ItemLink, now func() time.Time) (*Snapshot, error) {
	pr, err := FindPRForWorkItem(ctx, r, link)
	if err == nil {
		return BuildSnapshot(ctx, r, strconv.Itoa(pr.Number), now)
	}
	if ctx.Err() != nil {
		return nil, err
	}
	s := &Snapshot{Available: true, WorkItem: link.ID, Checks: []Check{}, FetchedAt: now().UTC()}
	if errors.Is(err, ErrNoPR) {
		s.Reason = fmt.Sprintf("no pull request found for %s", link.ID)
	} else {
		s.Available, s.Reason = false, err.Error()
	}
	return s, nil
}

// prHealth is the fast state the gate and feature show read: the linked PR,
// its checks and (for the gate) its review. reviewFailed is set when the
// review was asked for and could not be read.
type prHealth struct {
	pr           *LinkedPR
	checks       []Check
	review       *Review
	reviewFailed bool
}

// readPRHealth finds the item's PR and reads its checks and, when withReview, its
// mergeability and review threads. A failed lookup or checks read is an
// error; a failed review read only sets reviewFailed.
func readPRHealth(ctx context.Context, r Runner, link ItemLink, withReview bool) (*prHealth, error) {
	pr, err := FindPRForWorkItem(ctx, r, link)
	if err != nil {
		return nil, err
	}
	checks, err := FetchChecks(ctx, r, pr.Number)
	if err != nil {
		return nil, err
	}
	h := &prHealth{pr: pr, checks: checks}
	if withReview {
		rv, _, err := FetchReview(ctx, r, &PR{Number: pr.Number, URL: pr.URL})
		h.review, h.reviewFailed = rv, err != nil
	}
	return h, nil
}

// warnReasons names what makes the PR need attention: failed or cancelled
// checks, a conflict, unresolved review threads. Empty means healthy.
func (h *prHealth) warnReasons() []string {
	var failed, cancelled int
	for _, c := range h.checks {
		switch c.Bucket {
		case BucketFail:
			failed++
		case BucketCancel:
			cancelled++
		}
	}
	var reasons []string
	if failed > 0 {
		reasons = append(reasons, plural(failed, "failed check"))
	}
	if cancelled > 0 {
		reasons = append(reasons, plural(cancelled, "cancelled check"))
	}
	if rv := h.review; rv != nil {
		if rv.Mergeable == "CONFLICTING" || rv.MergeState == "DIRTY" {
			reasons = append(reasons, "merge conflict")
		}
		if rv.ThreadsOpen > 0 {
			reasons = append(reasons, plural(rv.ThreadsOpen, "unresolved review thread"))
		}
	}
	return reasons
}

// plural is "1 <noun>" or "<n> <noun>s".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// GateWarning returns the one WARN line for the item's linked PR, or "" when it
// is healthy, not OPEN, none is linked, or the lookup or checks read fails.
// A failed review read still warns from the checks, marked "(review not
// read)". The whole lookup is bounded by timeout.
func GateWarning(ctx context.Context, r Runner, link ItemLink, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	h, err := readPRHealth(ctx, r, link, true)
	if err != nil || h.pr.State != "OPEN" {
		return ""
	}
	reasons := h.warnReasons()
	if len(reasons) == 0 {
		return ""
	}
	why := strings.Join(reasons, ", ")
	if h.reviewFailed {
		why += " (review not read)"
	}
	return fmt.Sprintf("WARN: linked PR #%d (%s) needs attention: %s — %s", h.pr.Number, h.pr.State, why, h.pr.URL)
}

// ShowLine returns "PR #N <state> · CI <counts>" for the item's linked PR, or ""
// when none is linked or any gh read fails. Bounded by timeout.
func ShowLine(ctx context.Context, r Runner, link ItemLink, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	h, err := readPRHealth(ctx, r, link, false)
	if err != nil {
		return ""
	}
	c := countChecks(h.checks)
	return fmt.Sprintf("PR #%d %s · CI %d pass, %d fail, %d pending", h.pr.Number, h.pr.State, c.Pass, c.Fail, c.Pending)
}
