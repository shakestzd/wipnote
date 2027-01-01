package cloud

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// ErrNotGitHub refuses a project whose origin is not a github.com repository: a
// cloud session clones GitHub.
var ErrNotGitHub = errors.New("cloud: the project's origin is not a github.com repository")

// ErrURLSecret refuses an origin that holds more than an address: it would be
// copied to the clone's config, which claude reads.
var ErrURLSecret = errors.New("cloud: the project's origin holds a user name, password or token")

// urlSecret finds one before the host. A token can stand where a user name does,
// so an https address may hold neither; ssh needs its user name.
var urlSecret = regexp.MustCompile(`(?i)^(?:https?://[^/]*@|(?:[a-z+]+://)?[^/]*:[^/]*@)`)

// repository is a GitHub repository's identity: github.com/<owner>/<name> in
// lower case, because GitHub ignores case.
type repository string

var githubURL = regexp.MustCompile(`(?i)^(?:(?:https|ssh)://(?:[^-/@\s][^/@\s]*@)?github\.com(?::\d+)?/|(?:[^-/@\s][^/@\s]*@)?github\.com:/?)([a-z0-9][a-z0-9_-]*)/([a-z0-9._-]+?)(?:\.git)?/?$`)

// GitHubName returns owner/name without credentials, or an empty string for other origins.
func GitHubName(url string) string {
	m := githubURL.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

func parseRepository(url string) (repository, bool) {
	name := GitHubName(url)
	if name == "" {
		return "", false
	}
	return repository(strings.ToLower("github.com/" + name)), true
}

// originOf returns the project's origin as it is configured, and the repository
// it names. The refusal does not show the URL, which can hold a password.
func originOf(ctx context.Context, project string) (string, repository, error) {
	url, err := git(ctx, project, "config", "--get-all", "remote.origin.url")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1: there is no origin
		return "", "", err
	}
	repo, ok := parseRepository(url)
	if urlSecret.MatchString(url) {
		return "", "", fmt.Errorf("%w: in %s, set origin to the address without it, and let a git credential helper sign in", ErrURLSecret, project)
	}
	if !ok {
		return "", "", fmt.Errorf("%w: set origin in %s to its https://github.com/ or git@github.com: address", ErrNotGitHub, project)
	}
	return url, repo, nil
}
