package gitwatch

import (
	"context"
	"fmt"
	"strings"
)

// MergedPull is a merged pull request, by the commit that its head was.
type MergedPull struct {
	Number int
	Head   string
}

// MergedPulls are the pull requests of repo (host/owner/name) with commit in
// them that merged into base. After a squash merge only GitHub knows them:
// base then holds none of their commits.
func MergedPulls(ctx context.Context, r Runner, repo, base, commit string) ([]MergedPull, error) {
	host, name, _ := strings.Cut(repo, "/")
	var raw []struct {
		Number   int    `json:"number"`
		MergedAt string `json:"merged_at"`
		Head     struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	args := ghAPIArgs(repoRef{Host: host}, "repos/"+name+"/commits/"+commit+"/pulls?per_page=100")
	if err := ghJSON(ctx, r, &raw, args...); err != nil {
		return nil, fmt.Errorf("find the merged pull requests: %w", err)
	}
	var out []MergedPull
	for _, p := range raw {
		if p.MergedAt != "" && p.Base.Ref == base {
			out = append(out, MergedPull{Number: p.Number, Head: p.Head.SHA})
		}
	}
	return out, nil
}
