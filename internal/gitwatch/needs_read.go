package gitwatch

import (
	"context"
	"errors"
	"strconv"
	"time"
)

// These queries serve only Needs. ci status and ci watch poll, so they keep
// the light reviewQuery. Each takes $after, the cursor of the page before.
const (
	// checksQuery reads the merge state and the checks of the head commit.
	// Each check names its own commit, which readHead compares with the head.
	checksQuery = `query($owner:String!,$name:String!,$n:Int!,$after:String){repository(owner:$owner,name:$name){pullRequest(number:$n){` +
		`headRefOid mergeable mergeStateStatus ` +
		`commits(last:1){nodes{commit{statusCheckRollup{contexts(first:100,after:$after){pageInfo{hasNextPage endCursor} nodes{__typename ` +
		`... on CheckRun{name status conclusion startedAt completedAt detailsUrl checkSuite{commit{oid} workflowRun{event workflow{name}}}} ` +
		`... on StatusContext{context state targetUrl createdAt commit{oid}}}}}}}}}}}`

	threadsQuery = `query($owner:String!,$name:String!,$n:Int!,$after:String){repository(owner:$owner,name:$name){pullRequest(number:$n){` +
		`reviewThreads(first:100,after:$after){pageInfo{hasNextPage endCursor} ` +
		`nodes{id isResolved isOutdated path line comments(first:100)` + commentsFields + `}}}}}`

	commentsQuery = `query($id:ID!,$after:String){node(id:$id){... on PullRequestReviewThread{` +
		`comments(first:100,after:$after)` + commentsFields + `}}}`

	commentsFields = `{pageInfo{hasNextPage endCursor} nodes{id url body author{__typename login}}}`
)

type checksNode struct {
	HeadRefOid       string `json:"headRefOid"`
	Mergeable        string `json:"mergeable"`
	MergeStateStatus string `json:"mergeStateStatus"`
	Commits          *struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct {
					Contexts *struct {
						PageInfo pageInfo     `json:"pageInfo"`
						Nodes    []needsCheck `json:"nodes"`
					} `json:"contexts"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

type commitOID struct {
	OID string `json:"oid"`
}

// needsCheck is a CheckRun or, with Context, a StatusContext.
type needsCheck struct {
	TypeName    string    `json:"__typename"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"startedAt"`
	CompletedAt time.Time `json:"completedAt"`
	DetailsURL  string    `json:"detailsUrl"`
	CheckSuite  struct {
		Commit      commitOID `json:"commit"`
		WorkflowRun struct {
			Event    string `json:"event"`
			Workflow struct {
				Name string `json:"name"`
			} `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"checkSuite"`

	Context   string    `json:"context"`
	State     string    `json:"state"`
	TargetURL string    `json:"targetUrl"`
	CreatedAt time.Time `json:"createdAt"`
	Commit    commitOID `json:"commit"`
}

// raw is c as the row gh pr checks prints for it.
func (c needsCheck) raw() rawCheck {
	if c.TypeName == "StatusContext" {
		return rawCheck{Name: c.Context, State: c.State, StartedAt: c.CreatedAt, Link: c.TargetURL}
	}
	state := c.Status
	if state == "COMPLETED" {
		state = c.Conclusion
	}
	run := c.CheckSuite.WorkflowRun
	return rawCheck{Name: c.Name, State: state, StartedAt: c.StartedAt, CompletedAt: c.CompletedAt, Link: c.DetailsURL,
		Workflow: run.Workflow.Name, Event: run.Event}
}

// commit is the commit GitHub reports c for, "" when it does not say.
func (c needsCheck) commit() string {
	if c.TypeName == "StatusContext" {
		return c.Commit.OID
	}
	return c.CheckSuite.Commit.OID
}

// headState is the head commit of a PR with its merge state and checks.
type headState struct {
	oid    string
	merge  *Review // only its merge fields; nil when not read
	checks []Check
}

// readHead reads each page of PR n's head state. The head and the merge state
// are those of the last page. left counts the checks it leaves out, because
// GitHub reports them for another commit: somebody pushed meanwhile. An error
// means that a part is missing.
func readHead(ctx context.Context, r Runner, repo repoRef, n int) (h headState, left int, err error) {
	var all []needsCheck
	err = readPages(ctx, r, prQueryArgs(repo, n, checksQuery), "", func(a *prAnswer[checksNode]) *pageInfo {
		node := a.pullRequest()
		if node == nil {
			return nil
		}
		h.oid = node.HeadRefOid
		h.merge = reviewFromView(rawReviewView{Mergeable: node.Mergeable, MergeStateStatus: node.MergeStateStatus})
		checks, next := node.checks()
		all = append(all, checks...)
		return next
	})
	var rows []rawCheck
	for _, c := range all {
		switch {
		case c.TypeName == "": // null: GitHub could not send it, and says so
		case c.commit() == "" || c.commit() != h.oid:
			left++
		default:
			rows = append(rows, c.raw())
		}
	}
	h.checks = latestChecks(rows)
	SortChecks(h.checks)
	return h, left, err
}

// checks is the page of checks in n. The pageInfo is nil when GitHub did not
// send the list, and empty when no check ran.
func (n *checksNode) checks() ([]needsCheck, *pageInfo) {
	if n.Commits == nil {
		return nil, nil
	}
	if len(n.Commits.Nodes) == 0 || n.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
		return nil, &pageInfo{}
	}
	list := n.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts // the query asks for one commit
	if list == nil {
		return nil, nil
	}
	return list.Nodes, &list.PageInfo
}

// readHeadOID reads which commit is PR n's head now.
func readHeadOID(ctx context.Context, r Runner, n int) (string, error) {
	var view struct {
		HeadRefOid string `json:"headRefOid"`
	}
	err := ghJSON(ctx, r, &view, headArgs(n)...)
	if err == nil && view.HeadRefOid == "" {
		err = errors.New("GitHub answered without it")
	}
	return view.HeadRefOid, err
}

func headArgs(n int) []string {
	return []string{"pr", "view", strconv.Itoa(n), "--json", "headRefOid"}
}

type threadsNode struct {
	ReviewThreads *struct {
		PageInfo pageInfo    `json:"pageInfo"`
		Nodes    []rawThread `json:"nodes"`
	} `json:"reviewThreads"`
}

// rawThread is one PullRequestReviewThread. Line is 0 when the thread is on
// the whole file.
type rawThread struct {
	ID         string         `json:"id"`
	IsResolved bool           `json:"isResolved"`
	IsOutdated bool           `json:"isOutdated"`
	Path       string         `json:"path"`
	Line       int            `json:"line"`
	Comments   rawCommentPage `json:"comments"`
}

type rawCommentPage struct {
	PageInfo pageInfo     `json:"pageInfo"`
	Nodes    []rawComment `json:"nodes"`
}

// rawComment is one review comment. Author is nil for a deleted account. A
// comment that GitHub could not send is all empty and stays in the list, so
// that the second comment never counts as the first.
type rawComment struct {
	ID     string     `json:"id"`
	URL    string     `json:"url"`
	Body   string     `json:"body"`
	Author *rawAuthor `json:"author"`
}

// rawAuthor is a GraphQL Actor. TypeName tells a User from a Bot, whose
// Login has no "[bot]" suffix here.
type rawAuthor struct {
	TypeName string `json:"__typename"`
	Login    string `json:"login"`
}

// readOpenThreads reads PR n's threads that are neither resolved nor
// outdated, without the comments past the first page (see readComments). An
// error means that a part is missing.
func readOpenThreads(ctx context.Context, r Runner, repo repoRef, n int) ([]rawThread, error) {
	var open []rawThread
	seen := map[string]bool{"": true} // no id: GitHub could not send it, and says so
	err := readPages(ctx, r, prQueryArgs(repo, n, threadsQuery), "", func(a *prAnswer[threadsNode]) *pageInfo {
		node := a.pullRequest()
		if node == nil || node.ReviewThreads == nil {
			return nil
		}
		for _, t := range node.ReviewThreads.Nodes {
			if !t.IsResolved && !t.IsOutdated && !seen[t.ID] {
				seen[t.ID] = true
				open = append(open, t)
			}
		}
		return &node.ReviewThreads.PageInfo
	})
	return open, err
}

// readComments adds the comments past t's first page to it.
func readComments(ctx context.Context, r Runner, repo repoRef, t *rawThread) error {
	first := t.Comments.PageInfo
	if !first.HasNextPage {
		return nil
	}
	type answer struct {
		Node *struct {
			Comments *rawCommentPage `json:"comments"`
		} `json:"node"`
	}
	return readPages(ctx, r, commentsArgs(repo, t.ID), first.EndCursor, func(a *answer) *pageInfo {
		if a.Node == nil || a.Node.Comments == nil {
			return nil
		}
		t.Comments.Nodes = append(t.Comments.Nodes, a.Node.Comments.Nodes...)
		return &a.Node.Comments.PageInfo
	})
}

func commentsArgs(repo repoRef, thread string) []string {
	return append(ghAPIArgs(repo, "graphql"), "-f", "query="+commentsQuery, "-f", "id="+thread)
}
