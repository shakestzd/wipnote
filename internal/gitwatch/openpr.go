package gitwatch

import (
	"cmp"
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

// IsOrigin reports whether a gh command is for the repository that origin
// fetches from. named is the repository that the command gives, and host the
// value of GH_HOST. With neither it is. A name without a host is on host, or on
// github.com. What it cannot read is not origin.
func IsOrigin(ctx context.Context, r Runner, named, host string) bool {
	if named == "" && host == "" {
		return true
	}
	out, err := Git(ctx, r, "remote", "get-url", "origin")
	if err != nil {
		return false
	}
	origin := repoName(strings.TrimSpace(out))
	if named == "" {
		at, _, _ := strings.Cut(origin, "/")
		return strings.EqualFold(at, host)
	}
	name := repoName(named)
	if name == "" && strings.Count(named, "/") == 1 {
		name = cmp.Or(host, "github.com") + "/" + named
	} else if name == "" {
		name = named
	}
	return strings.EqualFold(name, origin)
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

// ReadOpenPR reads one pull request of repo as GitHub has it now.
func ReadOpenPR(ctx context.Context, r Runner, repo string, number int) (*OpenPR, error) {
	var pr OpenPR
	err := ghJSON(ctx, r, &pr, "pr", "view", strconv.Itoa(number), "--repo="+repo, "--json="+openPRFields)
	return &pr, err
}
