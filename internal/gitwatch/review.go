package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// reviewFields is the --json field list asked of gh pr view for review state.
const reviewFields = "reviewDecision,reviewRequests,mergeable,mergeStateStatus,baseRefOid"

// MergeableComputing replaces GitHub's UNKNOWN mergeable: GitHub is still
// computing mergeability in the background. It is never a conflict.
const MergeableComputing = "computing"

// decisionNone stands for an empty reviewDecision (no review policy applies).
const decisionNone = "none"

// reviewQuery reads, in one call, the PR's review threads and whether each
// check context on its head commit is required. Field names follow GitHub's
// GraphQL reference (PullRequest.reviewThreads, StatusCheckRollup.contexts,
// CheckRun/StatusContext.isRequired(pullRequestNumber:)).
const reviewQuery = `query($owner:String!,$name:String!,$n:Int!){repository(owner:$owner,name:$name){pullRequest(number:$n){` +
	`reviewThreads(first:100){nodes{isResolved isOutdated}} ` +
	`commits(last:1){nodes{commit{statusCheckRollup{contexts(first:100){nodes{__typename ` +
	`... on CheckRun{name isRequired(pullRequestNumber:$n) checkSuite{workflowRun{workflow{name}}}} ` +
	`... on StatusContext{context isRequired(pullRequestNumber:$n)}}}}}}}}}}`

// Review is a pull request's review and merge state.
type Review struct {
	Decision        string   `json:"decision"`
	Requested       []string `json:"requested"`
	ThreadsOpen     int      `json:"threads_open"`
	ThreadsOutdated int      `json:"threads_outdated"`
	Mergeable       string   `json:"mergeable"`
	MergeState      string   `json:"merge_state"`

	// incomplete is GitHub's reason when it sent only part of the threads
	// or required checks.
	incomplete string
}

type rawReviewView struct {
	ReviewDecision string `json:"reviewDecision"`
	ReviewRequests []struct {
		Login string `json:"login"`
		Name  string `json:"name"`
		Slug  string `json:"slug"`
	} `json:"reviewRequests"`
	Mergeable        string `json:"mergeable"`
	MergeStateStatus string `json:"mergeStateStatus"`
	BaseRefOid       string `json:"baseRefOid"`
}

// repoRef names the repository a PR lives in, read from its URL.
type repoRef struct{ Host, Owner, Name string }

// FetchReview reads the review state of pr and which of its check contexts
// are required. pr.URL supplies owner and repo, so no extra call is made.
// The same view read fills pr.BaseOID.
func FetchReview(ctx context.Context, r Runner, pr *PR) (*Review, map[checkKey]bool, error) {
	repo, err := repoFromURL(pr.URL)
	if err != nil {
		return nil, nil, err
	}
	var view rawReviewView
	if err := ghJSON(ctx, r, &view, "pr", "view", strconv.Itoa(pr.Number), "--json", reviewFields); err != nil {
		return nil, nil, fmt.Errorf("review of PR #%d: %w", pr.Number, err)
	}
	var gql prAnswer[rawPRNode]
	err = fetchGraphQL(ctx, r, &gql, reviewGraphQLArgs(repo, pr.Number)...)
	node := gql.pullRequest()
	if node == nil {
		if err == nil {
			err = errors.New("GraphQL response has no pull request")
		}
		return nil, nil, fmt.Errorf("review threads of PR #%d: %w", pr.Number, err)
	}
	pr.BaseOID = view.BaseRefOid
	rv := reviewFromView(view)
	rv.ThreadsOpen, rv.ThreadsOutdated = countThreads(node)
	if err != nil {
		rv.incomplete = err.Error()
	}
	return rv, requiredContexts(node), nil
}

// FetchReviewState reads only the review decision, requested reviewers and
// mergeability of PR n: one gh call, with no thread counts or required
// checks. status --all uses it to keep its gh calls per project low.
func FetchReviewState(ctx context.Context, r Runner, n int) (*Review, error) {
	var view rawReviewView
	if err := ghJSON(ctx, r, &view, "pr", "view", strconv.Itoa(n), "--json", reviewFields); err != nil {
		return nil, fmt.Errorf("review of PR #%d: %w", n, err)
	}
	return reviewFromView(view), nil
}

func reviewFromView(v rawReviewView) *Review {
	rv := &Review{Decision: v.ReviewDecision, Requested: []string{},
		Mergeable: v.Mergeable, MergeState: v.MergeStateStatus}
	if rv.Decision == "" {
		rv.Decision = decisionNone
	}
	if rv.Mergeable == "UNKNOWN" || rv.Mergeable == "" {
		rv.Mergeable = MergeableComputing
	}
	for _, req := range v.ReviewRequests {
		// gh exports a user as login, a team as name and slug.
		who := req.Login
		if who == "" {
			who = req.Slug
		}
		if who == "" {
			who = req.Name
		}
		if who != "" {
			rv.Requested = append(rv.Requested, who)
		}
	}
	return rv
}

// ghAPIArgs is the gh argv (without "gh") that starts a call of endpoint.
// --hostname is added only for a host other than github.com.
func ghAPIArgs(repo repoRef, endpoint string) []string {
	args := []string{"api", endpoint}
	if repo.Host != "github.com" {
		args = append(args, "--hostname", repo.Host)
	}
	return args
}

// reviewGraphQLArgs is the gh argv (without "gh") for the review query.
func reviewGraphQLArgs(repo repoRef, n int) []string { return prQueryArgs(repo, n, reviewQuery) }

// prQueryArgs is the gh argv (without "gh") for a query about PR n.
func prQueryArgs(repo repoRef, n int, query string) []string {
	return append(ghAPIArgs(repo, "graphql"), "-f", "query="+query,
		"-F", "owner="+repo.Owner, "-F", "name="+repo.Name, "-F", "n="+strconv.Itoa(n))
}

// repoFromURL reads host, owner and repo from a PR URL of the form
// https://<host>/<owner>/<repo>/pull/<n>.
func repoFromURL(raw string) (repoRef, error) {
	u, err := url.Parse(raw)
	if err == nil && u.Host != "" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 4 && parts[2] == "pull" && parts[0] != "" && parts[1] != "" {
			return repoRef{Host: u.Host, Owner: parts[0], Name: parts[1]}, nil
		}
	}
	return repoRef{}, fmt.Errorf("cannot read owner/repo from PR URL %q", raw)
}

// MarkRequired sets Check.Required for each check whose name and workflow
// match a required context.
func MarkRequired(checks []Check, required map[checkKey]bool) {
	for i := range checks {
		if required[checks[i].key()] {
			checks[i].Required = true
		}
	}
}

// attachReview reads s.PR's review into s and marks required checks. Any
// failure becomes a note and leaves s.Review nil; only a cancelled or
// expired ctx is returned as an error.
func attachReview(ctx context.Context, r Runner, s *Snapshot) error {
	rv, required, err := FetchReview(ctx, r, s.PR)
	if err != nil {
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), err)
		}
		s.Notes = append(s.Notes, "review not read: "+err.Error())
		return nil
	}
	if rv.incomplete != "" {
		s.Notes = append(s.Notes, "review is not complete: "+rv.incomplete)
	}
	s.Review, s.required = rv, required
	MarkRequired(s.Checks, required)
	return nil
}
