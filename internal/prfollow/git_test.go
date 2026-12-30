package prfollow

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// template holds the one repository that every test copies.
var template string

const gitConfig = "[user]\nname = Test\nemail = test@example.test\n[init]\ndefaultBranch = main\n" +
	"[gc]\nauto = 0\n[maintenance]\nauto = false\n[core]\nfsync = none\n"

// TestMain sets the environment once, so that tests can run at the same time.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "prfollow")
	if err != nil {
		panic(err)
	}
	template = filepath.Join(dir, "template")
	global := filepath.Join(dir, "gitconfig")
	paths.ClearGitLocation()
	for name, value := range map[string]string{"HOME": dir, "GIT_CONFIG_GLOBAL": global, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_COUNT": "0"} {
		_ = os.Setenv(name, value)
	}
	if err := os.WriteFile(global, []byte(gitConfig), 0o644); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// repo is a work tree on branch fix/one with a bare origin beside it.
type repo struct {
	t            *testing.T
	work, origin string
}

func repoIn(t *testing.T, root string) repo {
	return repo{t: t, work: filepath.Join(root, "work"), origin: filepath.Join(root, "origin.git")}
}

var makeTemplate sync.Once

func newRepo(t *testing.T) repo {
	t.Helper()
	makeTemplate.Do(func() {
		r := repoIn(t, template)
		for _, dir := range []string{r.work, r.origin} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		r.in(r.origin, "init", "-q", "--bare", "--template=")
		r.git("init", "-q", "--template=")
		r.git("remote", "add", "origin", r.origin)
		r.commit("base.txt", "base")
		r.git("push", "-q", "origin", "main")
		r.git("checkout", "-q", "-b", "fix/one")
		r.commit("one.txt", "one")
		r.git("push", "-q", "origin", "fix/one")
	})
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(template)); err != nil {
		t.Fatal(err)
	}
	r := repoIn(t, root)
	r.git("remote", "set-url", "origin", r.origin)
	return r
}

// each runs check for every case, at the same time.
func each[C any](t *testing.T, cases map[string]C, check func(*testing.T, C)) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { t.Parallel(); check(t, c) })
	}
}

func (r repo) in(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) git(args ...string) string { r.t.Helper(); return r.in(r.work, args...) }

func (r repo) write(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.work, name), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit(name, text string) string {
	r.t.Helper()
	r.write(name, text)
	r.git("add", name)
	r.git("commit", "-q", "-m", "add "+name)
	return r.git("rev-parse", "HEAD")
}

// remote is the commit fix/one has on origin.
func (r repo) remote() string { r.t.Helper(); return r.in(r.origin, "rev-parse", "refs/heads/fix/one") }

// follow is the Git of a follow of fix/one, with its worktree beside the clone.
func (r repo) follow() Git {
	r.t.Helper()
	run := gitwatch.ExecRunner{Dir: r.work}
	dir := filepath.Join(filepath.Dir(r.work), "tree")
	gate := &Gate{Reads: run, Pushes: run}
	if err := gate.Allow(Target{Branch: "fix/one", URL: r.origin, Dir: dir}); err != nil {
		r.t.Fatal(err)
	}
	return Git{Runner: gate, URL: r.origin, Dir: dir}
}

func TestGitFetchWritesNoRef(t *testing.T) {
	t.Parallel()
	r, ctx := newRepo(t), context.Background()
	other := filepath.Join(t.TempDir(), "other")
	r.in(r.work, "clone", "-q", "-b", "fix/one", r.origin, other)
	r.in(other, "commit", "-q", "--allow-empty", "-m", "theirs")
	r.in(other, "push", "-q", "origin", "fix/one")
	refs := r.git("for-each-ref")
	head, err := r.follow().Fetch(ctx, "fix/one")
	if err != nil || head != r.remote() || r.git("for-each-ref") != refs {
		t.Errorf("fetched %q, %v; refs\n%s", head, err, r.git("for-each-ref"))
	}
	if ok, err := r.follow().Contains(ctx, head, r.git("rev-parse", "HEAD")); err != nil || !ok {
		t.Errorf("the fetched commit is not here: %v, %v", ok, err)
	}
	if _, err := r.follow().Fetch(ctx, "gone"); err == nil {
		t.Error("a branch that does not exist is an error")
	}
}

func TestGitFreshLeavesTheCheckoutAlone(t *testing.T) {
	t.Parallel()
	r, ctx := newRepo(t), context.Background()
	g, head := r.follow(), r.remote()
	r.write("mine.txt", "not committed")
	for range 2 {
		if err := g.Fresh(ctx, head); err != nil {
			t.Fatal(err)
		}
		if at, clean, err := g.Work(ctx); err != nil || at != head || !clean {
			t.Fatalf("a new worktree is at %q, clean %v, %v", at, clean, err)
		}
		r.in(g.Dir, "commit", "-q", "--allow-empty", "-m", "left over")
		if err := os.WriteFile(filepath.Join(g.Dir, "left.txt"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, clean, _ := g.Work(ctx); clean {
			t.Error("an untracked file makes the folder unclean")
		}
	}
	// A follow that was killed can leave a folder git no longer knows.
	r.git("worktree", "remove", "--force", g.Dir)
	if err := os.MkdirAll(filepath.Join(g.Dir, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := g.Fresh(ctx, head); err != nil {
		t.Errorf("over a left folder: %v", err)
	}
	if err := g.Drop(ctx); err != nil || strings.Contains(r.git("worktree", "list"), g.Dir) {
		t.Errorf("drop: %v\n%s", err, r.git("worktree", "list"))
	}
	if r.git("symbolic-ref", "--short", "HEAD") != "fix/one" || r.git("status", "--porcelain") != "?? mine.txt" {
		t.Error("the person's checkout changed")
	}
}

func TestGitFailuresAreNotAnswers(t *testing.T) {
	t.Parallel()
	r, ctx := newRepo(t), context.Background()
	g := r.follow()
	if ok, err := g.Contains(ctx, r.remote(), r.git("rev-parse", "main")); err != nil || !ok {
		t.Errorf("contains base: %v, %v", ok, err)
	}
	if ok, err := g.Contains(ctx, r.git("rev-parse", "main"), r.remote()); err != nil || ok {
		t.Errorf("a plain no: %v, %v", ok, err)
	}
	if _, err := g.Contains(ctx, shaA, r.remote()); err == nil || !strings.Contains(err.Error(), "128") {
		t.Errorf("a commit that is not there is a failure with its exit code: %v", err)
	}
}

// folding is a worktree at a pull request of two commits, one.txt and two.txt.
func folding(t *testing.T) (repo, Git, string) {
	r := newRepo(t)
	r.commit("two.txt", "two")
	r.git("push", "-q", "origin", "fix/one")
	g := r.follow()
	if err := g.Fresh(context.Background(), r.remote()); err != nil {
		t.Fatal(err)
	}
	return r, g, r.git("rev-parse", "main")
}

// change commits text to name in the worktree and returns the commit.
func (r repo) change(g Git, name, text string, commit ...string) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(g.Dir, name), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.in(g.Dir, "add", name)
	r.in(g.Dir, append([]string{"commit", "-q"}, commit...)...)
	return r.in(g.Dir, "rev-parse", "HEAD")
}

func TestFoldKeepsTheFilesAndEveryCommit(t *testing.T) {
	t.Parallel()
	r, g, base := folding(t)
	r.git("config", "rebase.updateRefs", "true") // must not move the person's branches
	local := r.git("for-each-ref", "refs/heads")
	r.change(g, "one.txt", "one fixed", "--fixup=HEAD~1")
	commit := r.change(g, "three.txt", "three", "-m", "add three.txt")
	folded, err := g.Fold(context.Background(), base, commit)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.git("log", "--format=%s", base+".."+folded); got != "add three.txt\nadd two.txt\nadd one.txt" {
		t.Errorf("commits after the fold:\n%s", got)
	}
	if r.git("diff", commit, folded) != "" || r.git("show", folded+"~2:one.txt") != "one fixed" {
		t.Error("the fix is not in the commit it belongs to")
	}
	if got := r.git("for-each-ref", "refs/heads"); got != local {
		t.Errorf("branches moved:\n%s", got)
	}
}

func TestFoldRefusesWhatItCannotFoldCleanly(t *testing.T) {
	t.Parallel()
	cases := map[string]func(repo, Git) string{
		"a fixup of no commit here": func(r repo, g Git) string { return r.change(g, "one.txt", "x", "-m", "fixup! something else") },
		"a changed subject": func(r repo, g Git) string {
			r.change(g, "one.txt", "x", "-m", "amend! add one.txt\n\nanother name")
			return r.in(g.Dir, "rev-parse", "HEAD")
		},
		"a conflict on the way": func(r repo, g Git) string {
			r.change(g, "one.txt", "later", "-m", "change one.txt")
			return r.change(g, "one.txt", "x", "--fixup=HEAD~2")
		},
		"a commit that is undone": func(r repo, g Git) string {
			r.in(g.Dir, "rm", "-q", "two.txt")
			r.in(g.Dir, "commit", "-q", "--fixup=HEAD")
			return r.in(g.Dir, "rev-parse", "HEAD")
		},
	}
	each(t, cases, func(t *testing.T, setup func(repo, Git) string) {
		r, g, base := folding(t)
		commit := setup(r, g)
		if folded, err := g.Fold(context.Background(), base, commit); !errors.Is(err, errFold) {
			t.Errorf("%q, %v\n%s", folded, err, r.git("log", "--format=%s", base+".."+folded))
		}
		if err := g.Fresh(context.Background(), r.remote()); err != nil {
			t.Errorf("no new worktree after a stopped fold: %v", err)
		}
	})
}

// otherTree answers every second read of a commit's files with another tree.
type otherTree struct {
	gitwatch.Runner
	tree  string
	reads *int
}

func (o otherTree) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if strings.HasSuffix(args[len(args)-1], "^{tree}") {
		if *o.reads++; *o.reads%2 == 0 {
			return []byte(o.tree), nil, 0, nil
		}
	}
	return o.Runner.Run(ctx, name, args...)
}

// A rebase that ends well keeps the files, so this rule is tested on its own.
func TestFoldRefusesOtherFiles(t *testing.T) {
	t.Parallel()
	r, g, base := folding(t)
	g.Runner = otherTree{g.Runner, r.git("rev-parse", "main^{tree}"), new(int)}
	commit := r.change(g, "one.txt", "x", "--fixup=HEAD~1")
	if folded, err := g.Fold(context.Background(), base, commit); !errors.Is(err, errFold) || !strings.Contains(err.Error(), "files") {
		t.Errorf("%q, %v", folded, err)
	}
}

func TestGitPushNeedsTheHeadThatWasRead(t *testing.T) {
	t.Parallel()
	r, g, _ := folding(t)
	ctx, read := context.Background(), r.remote()
	commit := r.change(g, "one.txt", "x", "-m", "fix")
	if err := g.Push(ctx, "fix/one", commit, shaA); err == nil || r.remote() != read {
		t.Fatalf("a push on another lease must fail and change nothing: %v", err)
	}
	// The person's own tag stays here, also when git is set to push tags along.
	r.git("config", "push.followTags", "true")
	r.git("tag", "-a", "mine", "-m", "not published", commit)
	if err := g.Push(ctx, "fix/one", commit, read); err != nil || r.remote() != commit {
		t.Fatalf("a push on the head that was read: %v", err)
	}
	if tags := r.in(r.origin, "tag"); tags != "" {
		t.Errorf("tags on the remote: %s", tags)
	}
}
