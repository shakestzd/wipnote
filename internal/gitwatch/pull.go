package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Pull is what a command that pushes to a PR must know and a PR does not say.
type Pull struct {
	PR
	Head     string // the head commit
	Default  string // the repository's default branch
	CloneURL string // where the repository is cloned from
	Fork     bool   // the head is in another repository
}

type rawPull struct {
	Title  string `json:"title"`
	State  string `json:"state"`
	Merged bool   `json:"merged"`
	URL    string `json:"html_url"`
	Head   struct {
		Ref  string `json:"ref"`
		SHA  string `json:"sha"`
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref  string `json:"ref"`
		Repo struct {
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
		} `json:"repo"`
	} `json:"base"`
}

// FetchPull reads pr again, with what it lacks. An answer without a head commit
// or a state is an error.
func FetchPull(ctx context.Context, r Runner, pr PR) (*Pull, error) {
	repo, err := repoFromURL(pr.URL)
	if err != nil {
		return nil, err
	}
	var raw rawPull
	err = ghJSON(ctx, r, &raw, ghAPIArgs(repo, fmt.Sprintf("repos/%s/%s/pulls/%d", repo.Owner, repo.Name, pr.Number))...)
	if err == nil && (raw.Head.SHA == "" || raw.State == "") {
		err = errors.New("the answer has no head commit or state")
	}
	if err != nil {
		return nil, fmt.Errorf("PR #%d: %w", pr.Number, err)
	}
	state := strings.ToUpper(raw.State)
	if raw.Merged {
		state = "MERGED"
	}
	return &Pull{
		PR:   PR{Number: pr.Number, Title: raw.Title, Branch: raw.Head.Ref, Base: raw.Base.Ref, State: state, URL: raw.URL},
		Head: raw.Head.SHA, Default: raw.Base.Repo.DefaultBranch, CloneURL: raw.Base.Repo.CloneURL,
		Fork: raw.Head.Repo.FullName != raw.Base.Repo.FullName,
	}, nil
}

const reviewersQuery = `query($owner:String!,$name:String!,$n:Int!,$after:String){repository(owner:$owner,name:$name){pullRequest(number:$n){` +
	`reviews(first:100,after:$after){pageInfo{hasNextPage endCursor} nodes{author{__typename login}}}}}}`

type reviewersNode struct {
	Reviews *struct {
		PageInfo struct {
			HasNextPage *bool  `json:"hasNextPage"`
			EndCursor   string `json:"endCursor"`
		} `json:"pageInfo"`
		Nodes *[]struct {
			Author *rawAuthor `json:"author"`
		} `json:"nodes"`
	} `json:"reviews"`
}

// ReviewedByPerson says whether any review of pr is by somebody who is not a
// bot. A deleted account counts as a person. An answer without the list, or
// without its page data, is an error and never "no".
func ReviewedByPerson(ctx context.Context, r Runner, pr PR) (bool, error) {
	repo, err := repoFromURL(pr.URL)
	if err != nil {
		return false, err
	}
	person := false
	err = readPages(ctx, r, prQueryArgs(repo, pr.Number, reviewersQuery), "", func(a *prAnswer[reviewersNode]) *pageInfo {
		node := a.pullRequest()
		if node == nil || node.Reviews == nil || node.Reviews.Nodes == nil || node.Reviews.PageInfo.HasNextPage == nil {
			return nil
		}
		for _, review := range *node.Reviews.Nodes {
			person = person || review.Author == nil || review.Author.TypeName != "Bot"
		}
		return &pageInfo{*node.Reviews.PageInfo.HasNextPage, node.Reviews.PageInfo.EndCursor}
	})
	if err != nil {
		return false, fmt.Errorf("reviews of PR #%d: %w", pr.Number, err)
	}
	return person, nil
}
