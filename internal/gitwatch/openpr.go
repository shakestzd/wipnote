package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// OpenPR is a pull request as the commands that change one see it.
type OpenPR struct {
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Draft   bool   `json:"isDraft"`
	State   string `json:"state"`
	Branch  string `json:"headRefName"`
	HeadSHA string `json:"headRefOid"`
	Base    string `json:"baseRefName"`
	Fork    bool   `json:"isCrossRepository"`
}

const openPRFields = "number,url,isDraft,state,headRefName,headRefOid,baseRefName,isCrossRepository"

// OriginRepo names the GitHub repository of origin the way gh's --repo takes
// it: host/owner/name, and returns the one address that a push to origin goes
// to. A clone that pushes to several addresses, or to another repository than
// it fetches from, is refused. No message shows an address, because it can
// hold a token.
func OriginRepo(ctx context.Context, r Runner) (name, pushURL string, err error) {
	var names [2]string
	for i, args := range [][]string{{"remote", "get-url", "origin"}, {"remote", "get-url", "--push", "--all", "origin"}} {
		out, err := Git(ctx, r, args...)
		if err != nil {
			return "", "", err
		}
		pushURL = strings.TrimSpace(out)
		if n := len(strings.Split(pushURL, "\n")); n > 1 {
			return "", "", fmt.Errorf("origin pushes to %d addresses, and the checks are for one: git remote -v", n)
		}
		if names[i] = repoName(pushURL); names[i] == "" {
			return "", "", errors.New("origin is not the address of a GitHub repository (host/owner/name): git remote -v")
		}
	}
	if !strings.EqualFold(names[0], names[1]) {
		return "", "", fmt.Errorf("origin fetches from %s and pushes to %s: a pull request needs one repository", names[0], names[1])
	}
	return names[0], pushURL, nil
}

// repoName reads host/owner/name from a URL or from scp's user@host:path, or
// returns "".
func repoName(address string) string {
	host, path := "", ""
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		host, path = u.Hostname(), u.Path
	} else if before, after, ok := strings.Cut(address, ":"); ok && !strings.Contains(before, "/") {
		host, path = before[strings.LastIndex(before, "@")+1:], after
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if host == "" || len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return host + "/" + parts[0] + "/" + parts[1]
}

// FindOpenPR is the open pull request of repo that merges its branch into
// base. All three must match. None is ErrNoPR. When the branch has only pull
// requests for another base, the error names one: it is another pull request,
// which the caller must not edit.
func FindOpenPR(ctx context.Context, r Runner, repo, branch, base string) (*OpenPR, error) {
	var list []OpenPR
	err := ghJSON(ctx, r, &list, "pr", "list", "--repo="+repo, "--head="+branch, "--state=open", "--limit=100", "--json="+openPRFields)
	if err != nil {
		return nil, err
	}
	var other *OpenPR
	for i, pr := range list {
		switch {
		case pr.Fork || pr.Branch != branch:
		case pr.Base == base:
			return &list[i], nil
		default:
			other = &list[i]
		}
	}
	if other != nil {
		return nil, fmt.Errorf("pull request #%d of %s merges into %s and not into %s: %s\n"+
			"  fix: pass --base %s, or close that pull request first", other.Number, branch, other.Base, base, other.URL, other.Base)
	}
	return nil, ErrNoPR
}

// OpenPulls are the open pull requests of repo, up to 1000.
func OpenPulls(ctx context.Context, r Runner, repo string) ([]OpenPR, error) {
	var list []OpenPR
	if err := ghJSON(ctx, r, &list, "pr", "list", "--repo="+repo, "--state=open", "--limit=1000", "--json="+openPRFields); err != nil {
		return nil, fmt.Errorf("read the open pull requests: %w", err)
	}
	return list, nil
}

// ReadOpenPR reads one pull request of repo as GitHub has it now.
func ReadOpenPR(ctx context.Context, r Runner, repo string, number int) (*OpenPR, error) {
	var pr OpenPR
	err := ghJSON(ctx, r, &pr, "pr", "view", strconv.Itoa(number), "--repo="+repo, "--json="+openPRFields)
	return &pr, err
}
