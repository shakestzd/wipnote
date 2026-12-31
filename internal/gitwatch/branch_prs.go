package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// branchPRFields asks for the newest pull requests of one head branch. gh's
// own --json has no merge queue field, so this read is GraphQL.
const branchPRFields = `{pageInfo{hasNextPage} nodes{createdAt state reviewDecision isInMergeQueue isCrossRepository}}`

// BranchPR is the state of the pull request that a branch is the head of.
type BranchPR struct {
	CreatedAt      time.Time `json:"createdAt"`
	State          string    `json:"state"`          // OPEN, CLOSED or MERGED
	ReviewDecision string    `json:"reviewDecision"` // "" when no review policy applies
	InMergeQueue   bool      `json:"isInMergeQueue"`
}

// rawBranchPRs is the answer for one branch, the most recently updated first.
type rawBranchPRs struct {
	PageInfo struct {
		HasNextPage bool `json:"hasNextPage"`
	} `json:"pageInfo"`

	Nodes []struct {
		BranchPR
		Fork bool `json:"isCrossRepository"`
	} `json:"nodes"`
}

// FetchBranchPRs reads all branches in one call, newest update first.
// A present nil slice marks an incomplete page. Empty branches are absent.
// A fork can reuse the same branch name, so only origin's PRs count.
func FetchBranchPRs(ctx context.Context, r Runner, branches []string) (map[string][]BranchPR, error) {
	if len(branches) == 0 {
		return nil, nil
	}
	origin, _, err := OriginRepo(ctx, r)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(origin, "/") // host/owner/name
	repo := repoRef{Host: parts[0], Owner: parts[1], Name: parts[2]}
	var answer struct {
		Repository map[string]*rawBranchPRs `json:"repository"`
	}
	if err := fetchGraphQL(ctx, r, &answer, branchPRsArgs(repo, branches)...); err != nil {
		return nil, err
	}
	found := map[string][]BranchPR{}
	for i, branch := range branches {
		list := answer.Repository[branchAlias(i)]
		if list == nil {
			return nil, errors.New("GitHub answered without the pull requests of " + branch)
		}
		if list.PageInfo.HasNextPage {
			found[branch] = nil
			continue
		}
		for _, n := range list.Nodes {
			if !n.Fork {
				found[branch] = append(found[branch], n.BranchPR)
			}
		}
	}
	return found, nil
}

func branchAlias(i int) string { return fmt.Sprintf("b%d", i) }

// branchPRsArgs is the gh argv (without "gh") of the read. Each branch is a
// variable, so its name is never part of the query text, and goes by -f,
// which sends it as plain text.
func branchPRsArgs(repo repoRef, branches []string) []string {
	var vars, lists strings.Builder
	var values []string
	for i, branch := range branches {
		b := branchAlias(i)
		fmt.Fprintf(&vars, ",$%s:String!", b)
		fmt.Fprintf(&lists, " %s:pullRequests(headRefName:$%s,first:20,orderBy:{field:UPDATED_AT,direction:DESC})%s", b, b, branchPRFields)
		values = append(values, "-f", b+"="+branch)
	}
	query := "query($owner:String!,$name:String!" + vars.String() + "){repository(owner:$owner,name:$name){" + lists.String() + "}}"
	return append(append(ghAPIArgs(repo, "graphql"), "-f", "query="+query, "-f", "owner="+repo.Owner, "-f", "name="+repo.Name), values...)
}
