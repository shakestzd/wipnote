package prfollow

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// urlSettings matches the git settings that decide where a fetch or push goes.
const urlSettings = `^(url\..*\.(push)?insteadof|remote\..*\.(push)?url)$`

// RemoteURLs are the URLs of a clone's remotes: Fetch as the settings name them
// and as git uses them, Push only the pushurl settings. No one holds a login.
type RemoteURLs struct{ Fetch, Push []string }

// Destination is the one URL the follow reads from and pushes to: the push URL
// of origin. It is an error unless that is repository, the clone URL of the
// pull request's repository, and when any remote's URL may hold a login. No
// error shows a URL.
func Destination(ctx context.Context, r gitwatch.Runner, repository string) (string, RemoteURLs, error) {
	g := Git{Runner: r}
	settings, err := g.urlSettings(ctx)
	if err != nil {
		return "", RemoteURLs{}, err
	}
	used, origin, err := g.usedURLs(ctx)
	if err != nil {
		return "", RemoteURLs{}, err
	}
	if len(origin) != 1 {
		return "", RemoteURLs{}, errors.New("origin must have one push URL, the pull request's repository")
	}
	if repository == "" || repoKey(origin[0]) != repoKey(repository) {
		return "", RemoteURLs{}, errors.New("origin pushes to another repository than the pull request's. " +
			"Follow it from a clone whose origin is that repository")
	}
	// The worker's guard needs the settings as well: git compares its rewrite
	// rules with them, and not with what the rules made of them.
	remotes := RemoteURLs{Fetch: used}
	for _, s := range settings {
		switch {
		case strings.HasSuffix(s.key, ".pushurl"):
			remotes.Push = append(remotes.Push, s.value)
		case strings.HasPrefix(s.key, "remote."):
			remotes.Fetch = append(remotes.Fetch, s.value)
		case strings.HasPrefix(origin[0], s.value):
			// git applied the rules once, and a push to its answer applies them again.
			return "", RemoteURLs{}, errors.New("a url.<base>.insteadOf or pushInsteadOf setting would send the push somewhere else")
		}
	}
	return origin[0], remotes, nil
}

type setting struct{ key, value string }

// urlSettings are the settings that name or rewrite a URL. Each is checked.
func (g Git) urlSettings(ctx context.Context) ([]setting, error) {
	out, err := g.must(ctx, "config", "--null", "--get-regexp", urlSettings)
	if err != nil {
		return nil, err
	}
	var all []setting
	for _, line := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		key, value, _ := strings.Cut(line, "\n")
		if mayHoldLogin(key) || mayHoldLogin(value) {
			if strings.HasPrefix(key, "url.") || strings.Contains(key, "://") {
				return nil, loginError("a git setting with a URL in its name")
			}
			return nil, loginError("the git setting " + key)
		}
		all = append(all, setting{key, value})
	}
	return all, nil
}

// usedURLs are the URLs that git fetches from and pushes to, with its rewrite
// rules applied, and origin's push URLs apart. Each is checked.
func (g Git) usedURLs(ctx context.Context) (all, origin []string, err error) {
	names, err := g.must(ctx, "remote")
	if err != nil {
		return nil, nil, err
	}
	for _, name := range strings.Fields(names) {
		fetch, err := g.must(ctx, "remote", "get-url", "--all", name)
		if err != nil {
			return nil, nil, err
		}
		push, err := g.must(ctx, "remote", "get-url", "--push", "--all", name)
		if err != nil {
			return nil, nil, err
		}
		for _, url := range strings.Split(fetch+"\n"+push, "\n") {
			if mayHoldLogin(url) {
				return nil, nil, loginError("the remote " + name)
			}
			if !slices.Contains(all, url) {
				all = append(all, url)
			}
		}
		if name == "origin" {
			origin = strings.Split(push, "\n")
		}
	}
	return all, origin, nil
}

func loginError(where string) error {
	return fmt.Errorf("%s has a URL with a login, a query or a fragment. Take that out, and let a credential helper keep the login", where)
}

// mayHoldLogin says whether a URL has a login, or a query or fragment, where one
// can hide under any name. The user of an ssh URL is fine.
func mayHoldLogin(url string) bool {
	return gitwatch.Mask(url) != url || strings.Contains(url, "://") && strings.ContainsAny(url, "?#")
}

var scpURL = regexp.MustCompile(`^(?:[^@/:]+@)?([^/:]+):([^:].*)$`)

// repoKey is host/owner/name of a repository URL, in any of git's forms for it.
// Any other text, such as a local path, is its own key.
func repoKey(raw string) string {
	host, path := splitURL(raw)
	if host == "" {
		return raw
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	return strings.ToLower(host + "/" + strings.TrimPrefix(path, "/"))
}

// Host is the name of the computer a repository URL points at, or empty for a
// local path.
func Host(raw string) string {
	host, _ := splitURL(raw)
	name, _, _ := strings.Cut(host, ":")
	return name
}

func splitURL(raw string) (host, path string) {
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		switch {
		case err == nil && (u.Scheme == "https" || u.Scheme == "http"):
			return u.Host, u.Path
		case err == nil && u.Scheme == "ssh":
			return u.Hostname(), u.Path
		}
		return "", raw
	}
	if m := scpURL.FindStringSubmatch(raw); m != nil {
		return m[1], m[2]
	}
	return "", raw
}
