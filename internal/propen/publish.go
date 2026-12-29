// Package propen publishes a checked branch: it pushes it, opens or updates
// its draft pull request, briefs the reviewer, reads the verdict and marks a
// reviewed pull request ready. It never merges, approves or comments.
package propen

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// remote is what the push address says about a branch and its base right now.
type remote struct {
	defaultBranch string
	tip, base     string // "" when it does not have the branch
}

// remoteGit runs a git command that talks to address. The config keeps git
// from rewriting the address a second time, and an error does not show it,
// because it can hold a token.
func remoteGit(ctx context.Context, r gitwatch.Runner, address string, args ...string) (string, error) {
	if strings.Contains(address, "=") {
		return "", errors.New("the address of origin holds a =, which git's config cannot name: write it as %3D")
	}
	keep := []string{"-c", "url." + address + ".insteadOf=" + address, "-c", "url." + address + ".pushInsteadOf=" + address}
	stdout, stderr, code, err := r.Run(ctx, "git", append(keep, args...)...)
	if err == nil && code != 0 {
		// The reason is not always in the first line.
		err = fmt.Errorf("git %s:\n%s", args[0], strings.ReplaceAll(string(stderr), address, "origin"))
	}
	return string(stdout), err
}

func readRemote(ctx context.Context, r gitwatch.Runner, address string, b prready.Branch) (remote, error) {
	out, err := remoteGit(ctx, r, address, "ls-remote", "--symref", address, "HEAD", "refs/heads/"+b.Name, "refs/heads/"+b.BaseName)
	var rem remote
	for _, line := range strings.Split(out, "\n") {
		value, name, _ := strings.Cut(line, "\t")
		target, symbolic := strings.CutPrefix(value, "ref: refs/heads/")
		switch {
		case symbolic && name == "HEAD":
			rem.defaultBranch = target
		case name == "refs/heads/"+b.Name:
			rem.tip = value
		case name == "refs/heads/"+b.BaseName:
			rem.base = value
		}
	}
	return rem, err
}

// Push makes the branch at address, origin's one push address, b.Head. It may
// replace only a commit that this clone's branch once held, and the lease on
// that commit stops the push when another program pushed in the meantime.
func Push(ctx context.Context, r gitwatch.Runner, address string, b prready.Branch) error {
	rem, err := readRemote(ctx, r, address, b)
	if err != nil {
		return err
	}
	if b.Name == rem.defaultBranch {
		return fmt.Errorf("%s is the default branch of origin: git switch -c <new-branch>", b.Name)
	}
	// The checks read what the branch adds to this one base.
	if rem.base != b.BaseSHA {
		return fmt.Errorf("%s on origin is not at commit %s, which the checks compared with\n"+
			"  fix: git fetch origin %s, then run wipnote pr open again", b.BaseName, b.BaseSHA, usage.ShellQuote(b.BaseName))
	}
	if rem.tip == b.Head {
		return nil
	}
	if rem.tip != "" {
		if err := mayReplace(ctx, r, b, rem.tip); err != nil {
			return err
		}
	}
	ref := "refs/heads/" + b.Name
	// Nothing but this commit: the checks did not read a tag or a submodule.
	_, err = remoteGit(ctx, r, address, "push", "--no-follow-tags", "--no-recurse-submodules",
		"--force-with-lease="+ref+":"+rem.tip, address, b.Head+":"+ref)
	return err
}

// mayReplace is an error unless sha is in the checked commit, or was the
// branch's tip before the rewrite that was checked. A remote-tracking ref
// proves neither: a background fetch moves it. The reflog also holds commits
// made after the checks, so the branch must still be where they read it. A
// commit that is published after this read moves the tip, and the lease fails.
func mayReplace(ctx context.Context, r gitwatch.Runner, b prready.Branch, sha string) error {
	if _, err := gitwatch.Git(ctx, r, "merge-base", "--is-ancestor", sha, b.Head); err == nil {
		return nil
	}
	ref := "refs/heads/" + b.Name
	now, err := gitwatch.Git(ctx, r, "rev-parse", "--verify", ref)
	if err != nil {
		return err
	}
	if now = strings.TrimSpace(now); now != b.Head {
		return fmt.Errorf("%s moved from commit %s to %s since the checks: run wipnote pr open again", b.Name, b.Head, now)
	}
	log, err := gitwatch.Git(ctx, r, "log", "--no-show-signature", "-g", "--format=%H", ref, "--")
	if err != nil || !slices.Contains(strings.Fields(log), sha) {
		return fmt.Errorf("origin/%s is at %s, which this branch never held, so a push would drop it\n"+
			"  fix: git fetch origin %s && git merge FETCH_HEAD", b.Name, sha[:10], usage.ShellQuote(b.Name))
	}
	return nil
}

var pullURL = regexp.MustCompile(`https?://\S+/pull/(\d+)\s*$`)

// Publish updates pr, the branch's open pull request in repo, or opens a draft
// when pr is nil. It changes no base, and leaves one that is ready as it is.
func Publish(ctx context.Context, r gitwatch.Runner, repo string, b prready.Branch, pr *gitwatch.OpenPR, title, body string) (*gitwatch.OpenPR, error) {
	dir, err := os.MkdirTemp("", "wipnote-pr-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "body.md")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		return nil, err
	}
	// One word per flag, so a title that starts with a dash stays a title.
	text := []string{"--repo=" + repo, "--title=" + title, "--body-file=" + file}
	if pr != nil {
		_, err = gitwatch.GH(ctx, r, slices.Concat([]string{"pr", "edit", strconv.Itoa(pr.Number)}, text)...)
		return pr, err
	}
	out, err := gitwatch.GH(ctx, r, slices.Concat([]string{"pr", "create", "--draft", "--head=" + b.Name, "--base=" + b.BaseName}, text)...)
	if err != nil {
		return nil, err
	}
	m := pullURL.FindStringSubmatch(out)
	if m == nil {
		return nil, fmt.Errorf("gh pr create printed no pull request link: %q", out)
	}
	n, err := strconv.Atoi(m[1])
	return &gitwatch.OpenPR{Number: n, URL: strings.TrimSpace(m[0]), Draft: true, Base: b.BaseName}, err
}
