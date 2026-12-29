package prfollow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// ErrRefused marks a command that is not on the follow's list.
var ErrRefused = errors.New("command is not allowed for pr follow")

// allowed lists every gh and git command the follow may run, word for word.
// {dir} and {url} are the target's own worktree and repository, and a word in
// angle brackets stands for one value (see values). What is missing is the
// rule: nothing here merges, approves, comments or resolves a thread, nothing
// changes the person's checkout, and the one push names a lease and one branch.
var allowed = compile(
	"gh pr list --head <ref> --state open --limit 100 --json number,isCrossRepository",
	"gh pr view <number> --json <fields>",
	"gh api repos/<name>/<name>/pulls/<number>",
	"gh api repos/<name>/<name>/collaborators/<name>/permission --method GET",
	"gh api graphql -f <query> -F owner=<name> -F name=<name> -F n=<number>",
	"gh api graphql -f <query> -F owner=<name> -F name=<name> -F n=<number> -f after=<node>",
	"gh api graphql -f <query> -f id=<node>",
	"gh api graphql -f <query> -f id=<node> -f after=<node>",
	"gh run view --job <number> --log-failed",
	"git symbolic-ref --quiet --short HEAD",
	"git rev-parse --path-format=absolute --git-common-dir",
	"git remote",
	"git remote get-url --all <ref>",
	"git remote get-url --push --all <ref>",
	"git config --null --get-regexp "+urlSettings,
	"git ls-remote {url} refs/heads/<ref>",
	"git fetch --no-tags --no-write-fetch-head {url} refs/heads/<ref>",
	"git rev-parse --verify <commit>^{tree}",
	"git rev-parse --verify --quiet "+checkedRefs+"<commit>",
	"git update-ref "+checkedRefs+"<commit> <commit>",
	"git update-ref -d "+checkedRefs+"<commit>",
	"git merge-base <commit> <commit>",
	"git merge-base --is-ancestor <commit> <commit>",
	"git rev-list --count --min-parents=2 <commit>..<commit>",
	"git log --no-show-signature --format=-%s <commit>..<commit>",
	"git log --no-show-signature --format="+identities+" <commit>..<commit>",
	"git -C {dir} var GIT_COMMITTER_IDENT",
	"git worktree add --force --detach {dir} <commit>",
	"git worktree remove --force {dir}",
	"git -C {dir} rev-parse --verify HEAD",
	"git -C {dir} status --porcelain --untracked-files=normal",
	foldCommand+" {dir} rebase --interactive --autosquash --no-update-refs --no-autostash --no-rebase-merges <commit> <commit>",
	"git -C {dir} push --no-follow-tags --no-recurse-submodules --force-with-lease=refs/heads/<ref>:<commit> {url} <commit>:refs/heads/<ref>",
)

// foldCommand starts the fold with editors that keep each text as it is.
const foldCommand = "env GIT_EDITOR=: GIT_SEQUENCE_EDITOR=: git -C"

// values are the patterns behind the angle brackets. None can start with a
// dash, hold a space or a colon, or mean something to a shell. The query is the
// exception: it is gitwatch's own text, and a document that starts with
// "query(" runs no mutation, since GitHub runs one operation of it.
var values = map[string]string{
	"<number>": `[0-9]+`,
	"<fields>": `[A-Za-z,]+`,
	"<name>":   `[A-Za-z0-9_.][A-Za-z0-9_.-]*`,
	"<node>":   `[A-Za-z0-9_+/=][A-Za-z0-9_+/=-]*`,
	"<query>":  `query=query\(.*`,
	"<commit>": `[0-9a-f]{40,64}`,
	"<ref>":    `[\pL\pN_][\pL\pM\pN_./@#+=-]*`,
}

var placeholder = regexp.MustCompile(`<[a-z]+>`)

func compile(lines ...string) [][]*regexp.Regexp {
	out := make([][]*regexp.Regexp, 0, len(lines))
	for _, line := range lines {
		var words []*regexp.Regexp
		for _, w := range strings.Fields(line) {
			words = append(words, compileWord(w))
		}
		out = append(out, words)
	}
	return out
}

func compileWord(w string) *regexp.Regexp {
	var b strings.Builder
	last := 0
	for _, at := range placeholder.FindAllStringIndex(w, -1) {
		b.WriteString(regexp.QuoteMeta(w[last:at[0]]) + values[w[at[0]:at[1]]])
		last = at[1]
	}
	return regexp.MustCompile(`^(?:` + b.String() + regexp.QuoteMeta(w[last:]) + `)$`)
}

// Target is the one place a follow may write to: Branch in the repository at
// URL. Dir is the worktree it works in.
type Target struct{ Branch, URL, Dir string }

// Gate is the one place the follow's gh and git calls go through, but for the
// reads of a Check. It is a
// gitwatch.Runner that refuses, before anything runs, each command that is not
// on the list. Pushes has its own runner because a pre-push hook takes longer
// than a read may.
type Gate struct {
	Reads  gitwatch.Runner
	Pushes gitwatch.Runner
	target Target // empty: no push and no worktree at all
	host   string // the pull request's own; empty: no command may name a host
}

// From sets the host of the pull request at url, the one that a command may name.
func (g *Gate) From(url string) { g.host, _ = splitURL(url) }

// Allow opens the gate for one target, and for no other. A caller asks Pushable
// first, and again before each push, because the default branch can change.
func (g *Gate) Allow(t Target) error {
	switch {
	case !validRef(t.Branch): // git or a shell could read it as something else
		return fmt.Errorf("branch name %q is not supported", t.Branch)
	case t.URL == "" || strings.HasPrefix(t.URL, "-") || !filepath.IsAbs(t.Dir):
		return errors.New("a follow needs a repository URL and the full path of its worktree")
	}
	g.target = t
	return nil
}

// Pushable says why nothing may be pushed to the pull request's branch, or nil.
func (pr PullRequest) Pushable() error {
	switch pr.Branch {
	case pr.Default, pr.Base:
		return fmt.Errorf("%s is the default or the base branch, so no push is allowed", pr.Branch)
	}
	if pr.Default == "" || pr.Base == "" {
		return errors.New("the default or the base branch is not known, so no push is allowed")
	}
	return nil
}

func validRef(name string) bool {
	return compileWord("<ref>").MatchString(name) && !strings.Contains(name, "..")
}

// Run implements gitwatch.Runner.
func (g *Gate) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	to, err := g.route(append([]string{name}, args...))
	if err != nil {
		return nil, nil, -1, err
	}
	return to.Run(ctx, name, args...)
}

// RunTail lets gitwatch read only the end of a log that can be huge.
func (g *Gate) RunTail(ctx context.Context, keep int, name string, args ...string) ([]byte, []byte, int, error) {
	to, err := g.route(append([]string{name}, args...))
	if err != nil {
		return nil, nil, -1, err
	}
	return gitwatch.RunTail(ctx, to, keep, name, args...)
}

// route is the runner for a command, or the refusal of one that is not allowed.
func (g *Gate) route(words []string) (gitwatch.Runner, error) {
	for i, w := range words {
		switch w {
		case "":
		case g.target.Dir:
			words[i] = "{dir}"
		case g.target.URL:
			words[i] = "{url}"
		case "{dir}", "{url}":
			words[i] = "" // only the target's own values may stand here
		}
	}
	// Each gh api read can carry a host in this place.
	if len(words) > 4 && words[0] == "gh" && words[1] == "api" && words[3] == "--hostname" && words[4] == g.host && g.host != "" {
		words = slices.Delete(words, 3, 5)
	}
	if !slices.ContainsFunc(allowed, func(p []*regexp.Regexp) bool { return matches(p, words) }) {
		return nil, fmt.Errorf("%w: %s", ErrRefused, strings.Join(words[:min(4, len(words))], " "))
	}
	// Only the push has this subcommand, and only it goes on from here.
	if words[0] != "git" || len(words) < 4 || words[1] != "-C" || words[3] != "push" {
		return g.Reads, nil
	}
	to := "refs/heads/" + g.target.Branch
	lease, refspec := words[len(words)-3], words[len(words)-1]
	if !strings.HasPrefix(lease, "--force-with-lease="+to+":") || !strings.HasSuffix(refspec, ":"+to) {
		return nil, fmt.Errorf("%w: a push may go only to the pull request's own branch", ErrRefused)
	}
	return g.Pushes, nil
}

func matches(pattern []*regexp.Regexp, words []string) bool {
	if len(pattern) != len(words) {
		return false
	}
	for i, p := range pattern {
		if !p.MatchString(words[i]) {
			return false
		}
	}
	return true
}
