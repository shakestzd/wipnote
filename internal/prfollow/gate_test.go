package prfollow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// anyRunner answers every command and records it.
type anyRunner struct{ calls []string }

func (r *anyRunner) Run(_ context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
	return nil, nil, 0, nil
}

var testTarget = Target{Branch: "fix/one", URL: "https://example.test/o/r.git", Dir: "/cache/pr-7"}

func testGate(t *testing.T) (*Gate, *anyRunner) {
	t.Helper()
	r := &anyRunner{}
	g := &Gate{Reads: r, Pushes: r}
	if err := g.Allow(testTarget); err != nil {
		t.Fatal(err)
	}
	return g, r
}

// forbidden are commands that the gate must refuse.
func forbidden() map[string]string {
	const push = "git -C /cache/pr-7 push --no-follow-tags --no-recurse-submodules "
	const lease = "--force-with-lease=refs/heads/fix/one:" + shaA
	const to = " https://example.test/o/r.git " + shaB + ":refs/heads/"
	return map[string]string{
		"merge":                               "gh pr merge 7 --squash",
		"approve":                             "gh pr review 7 --approve",
		"auto-merge":                          "gh pr merge 7 --auto --squash",
		"comment":                             "gh pr comment 7 --body x",
		"review comment":                      "gh pr review 7 --comment --body x",
		"comment through api":                 "gh api repos/{owner}/{repo}/issues/7/comments -f body=x",
		"write to an allowed path":            "gh api repos/o/r/pulls/7 -X PATCH -f state=closed",
		"resolve a thread":                    "gh api graphql -f query=mutation{resolveReviewThread(input:{threadId:\"x\"}){clientMutationId}}",
		"a mutation with a query's arguments": "gh api graphql -f query=mutation($id:ID!){resolve(id:$id)} -f id=x",
		"a permission changed":                "gh api repos/o/r/collaborators/me/permission --method PUT",
		"ready for review":                    "gh pr ready 7",
		"close":                               "gh pr close 7",
		"push to the default branch":          push + "--force-with-lease=refs/heads/main:" + shaA + to + "main",
		"push to the base branch":             push + "--force-with-lease=refs/heads/release:" + shaA + to + "release",
		"push to another branch":              push + "--force-with-lease=refs/heads/x:" + shaA + to + "x",
		"lease on one, push to other":         push + lease + to + "main",
		"lease on another branch":             push + "--force-with-lease=refs/heads/x:" + shaA + to + "fix/one",
		"push to a remote's name":             push + lease + " origin " + shaB + ":refs/heads/fix/one",
		"push to another repository":          push + lease + " https://example.test/o/x.git " + shaB + ":refs/heads/fix/one",
		"push of HEAD":                        push + lease + " https://example.test/o/r.git HEAD:refs/heads/fix/one",
		"push that git's settings can widen":  "git -C /cache/pr-7 push --no-follow-tags " + lease + to + "fix/one",
		"a branch moved by update-ref":        "git update-ref refs/heads/fix/one " + shaB,
		"push without a lease":                push + to + "fix/one",
		"push with --force":                   push + "--force" + to + "fix/one",
		"lease without a commit":              push + "--force-with-lease" + to + "fix/one",
		"lease and one more refspec":          push + lease + to + "fix/one " + shaB + ":refs/heads/main",
		"delete the branch":                   push + lease + " https://example.test/o/r.git :refs/heads/fix/one",
		"plain push":                          "git push",
		"push from another folder":            "git -C /work push " + lease + to + "fix/one",
		"remove another worktree":             "git worktree remove --force /work",
		"a placeholder as a value":            "git worktree remove --force {dir}",
		"rebase another folder":               foldCommand + " /work rebase --interactive --autosquash --no-update-refs --no-autostash --no-rebase-merges " + shaA + " " + shaB,
		"local commit":                        "git commit -m x",
		"reset":                               "git reset --hard",
		"config override":                     "git -c core.sshCommand=x fetch",
		"fetch into a ref":                    "git fetch --no-tags --no-write-fetch-head https://example.test/o/r.git +refs/heads/main:refs/heads/main",
		"the newest own PR":                   "gh pr list --author @me --state open --limit 1 --json number", "gh's own choice of a PR": "gh pr view --json number",
		"option as a branch":            "gh pr list --head --web --state open --limit 100 --json number,isCrossRepository",
		"push that may take tags along": "git -C /cache/pr-7 push " + lease + to + "fix/one", "another program": "sh -c true",
	}
}

func TestGateRefusesWhatTheFollowMustNeverDo(t *testing.T) {
	for name, line := range forbidden() {
		g, r := testGate(t)
		words := strings.Fields(line)
		_, _, _, err := g.Run(context.Background(), words[0], words[1:]...)
		if !errors.Is(err, ErrRefused) || len(r.calls) != 0 {
			t.Errorf("%s: want a refusal before anything runs, got %v, calls %q", name, err, r.calls)
		}
	}
}

// gitwatch names the host when it is not github.com. Only the pull request's own
// one may stand there, and only where gh api takes it.
func TestGateLetsOnlyThePullRequestsHostThrough(t *testing.T) {
	const own, read = "https://ghe.example.test:8443/o/r/pull/7", "gh api repos/o/r/pulls/7"
	for line, c := range map[string]struct {
		url string
		ok  bool
	}{
		read + " --hostname ghe.example.test:8443":                                                   {own, true},
		"gh api repos/o/r/collaborators/me/permission --hostname ghe.example.test:8443 --method GET": {own, true},
		"gh api graphql --hostname ghe.example.test:8443 -f query=query(x) -f id=T1":                 {own, true},
		read + " --hostname other.example.test":                                                      {own, false},
		read + " --hostname ghe.example.test":                                                        {own, false},
		read + " --hostname ghe.example.test:8443 --hostname ghe.example.test:8443":                  {own, false},
		read + " --hostname": {own, false},
		read + " --hostname ghe.example.test:8443 -X PATCH":                 {own, false},
		"gh run view --hostname ghe.example.test:8443 --job 5 --log-failed": {own, false},
		read + " --hostname github.com":                                     {"", false},
	} {
		g, r := testGate(t)
		if c.url != "" {
			g.From(c.url)
		}
		words := strings.Fields(line)
		_, _, _, err := g.Run(context.Background(), words[0], words[1:]...)
		if errors.Is(err, ErrRefused) == c.ok || c.ok && (len(r.calls) != 1 || r.calls[0] != line) {
			t.Errorf("%s: %v, ran %q", line, err, r.calls)
		}
	}
}

func TestGateLetsTheReadsAndTheLeasedPushThrough(t *testing.T) {
	g, r := testGate(t)
	ctx := context.Background()
	if _, _, err := gitwatch.OpenBranchPRs(ctx, g, "fix/one"); errors.Is(err, ErrRefused) {
		t.Errorf("the open pull requests of a branch: %v", err)
	}
	if _, err := (Git{Runner: g}).CurrentBranch(ctx); err != nil {
		t.Errorf("the current branch: %v", err)
	}
	// A branch may have the name of a subcommand.
	if _, _, err := gitwatch.OpenBranchPRs(ctx, g, "push"); errors.Is(err, ErrRefused) {
		t.Errorf("a branch named push: %v", err)
	}
	if _, _, _, err := g.RunTail(ctx, 10, "gh", "run", "view", "--job", "5", "--log-failed"); err != nil {
		t.Errorf("a log: %v", err)
	}
	if _, _, _, err := g.RunTail(ctx, 10, "gh", "run", "rerun", "5"); !errors.Is(err, ErrRefused) {
		t.Errorf("a rerun: %v", err)
	}
	if err := (Git{Runner: g, URL: testTarget.URL, Dir: testTarget.Dir}).Push(ctx, "fix/one", shaB, shaA); err != nil {
		t.Fatal(err)
	}
	want := "git -C /cache/pr-7 push --no-follow-tags --no-recurse-submodules --force-with-lease=refs/heads/fix/one:" + shaA + " https://example.test/o/r.git " + shaB + ":refs/heads/fix/one"
	if got := r.calls[len(r.calls)-1]; got != want {
		t.Errorf("push ran %q, want %q", got, want)
	}
}

func TestGateAllowRefusesAnOddTarget(t *testing.T) {
	for _, branch := range []string{"", "-x", "a b", "a:b", "$(x)", "a..b"} {
		g, to := &Gate{Reads: &anyRunner{}, Pushes: &anyRunner{}}, testTarget
		to.Branch = branch
		if err := g.Allow(to); err == nil {
			t.Errorf("Allow(%q) must fail", branch)
		}
		if err := (Git{Runner: g, URL: to.URL, Dir: to.Dir}).Push(context.Background(), branch, shaB, shaA); !errors.Is(err, ErrRefused) {
			t.Errorf("push to %q after a refused Allow: %v", branch, err)
		}
	}
	for _, to := range []Target{{"fix/one", "", "/x"}, {"fix/one", "--upload-pack=x", "/x"}, {"fix/one", "https://example.test/o/r", "x"}} {
		if err := (&Gate{}).Allow(to); err == nil {
			t.Errorf("Allow(%+v) must fail", to)
		}
	}
}

func TestPushable(t *testing.T) {
	for pr, want := range map[PullRequest]bool{
		{Branch: "fix/one", Base: "release", Default: "main"}: true,
		{Branch: "main", Base: "release", Default: "main"}:    false,
		{Branch: "release", Base: "release", Default: "main"}: false,
		{Branch: "fix/one", Base: "release"}:                  false,
		{Branch: "fix/one", Default: "main"}:                  false,
	} {
		if err := pr.Pushable(); (err == nil) != want {
			t.Errorf("%+v: %v", pr, err)
		}
	}
}

func TestValidRef(t *testing.T) {
	for name, want := range map[string]bool{
		"fix/one": true, "fix/\u00fcber": true, "fix/u\u0308ber": true, "\u4fee\u6b63/1": true,
		"-f": false, "a..b": false, "a b": false, "a:b": false, "a$(b)": false, "a\nb": false, "a;b": false, "": false,
	} {
		if validRef(name) != want {
			t.Errorf("validRef(%q) is not %v", name, want)
		}
	}
}
