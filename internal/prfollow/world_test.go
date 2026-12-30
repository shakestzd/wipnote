package prfollow

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// world is a follow over real git repositories, with a fake GitHub, worker,
// check, clock and notes. The repository is a local bare one.
type world struct {
	t     *testing.T
	repo  repo
	git   Git
	clock *gitwatch.FakeClock

	pr       PullRequest // Head is empty: a read answers the repository's own
	findings []gitwatch.Finding
	readErrs int            // the next reads fail
	onRead   func(read int) // runs before each read
	reads    int
	partial  [2]int // the first and the last read that miss a part

	work    func(Task) (Answer, error)
	tasks   []Task
	reasons func(commit string) []string
	bases   []string // what each check compared with

	onPush  func() // runs after a push arrived
	pushErr error  // what a push reports although it arrived
	hold    error  // a push does not arrive and reports this
	pushes  []string

	entries  []Entry
	onAppend func(Entry) error // runs before an entry is kept
	said     []string
}

func newWorld(t *testing.T, findings ...gitwatch.Finding) *world {
	w := &world{t: t, repo: newRepo(t), clock: &gitwatch.FakeClock{T: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}, pr: openPR, findings: findings}
	w.pr.Head = ""
	w.git = w.repo.follow()
	w.git.Runner.(*Gate).Pushes = pushRunner{w}
	w.work = func(Task) (Answer, error) { w.fixup("fixed"); return Answer{Verdict: Fixed, Session: "s1"}, nil }
	w.onPush = func() { w.findings = nil }
	return w
}

// fixup is a worker's fix of the pull request's newest commit.
func (w *world) fixup(text string) string {
	return w.repo.change(w.git, "one.txt", text, "--fixup=HEAD")
}

// moveMain gives main a commit that conflicts with one.txt.
func (w *world) moveMain() {
	w.repo.git("checkout", "-q", "main")
	w.repo.commit("one.txt", "main's one")
	w.repo.git("push", "-q", "origin", "main")
	w.repo.git("checkout", "-q", "fix/one")
}

// push is a push by somebody else.
func (w *world) push(text string) string {
	commit := w.repo.commit("other.txt", text)
	w.repo.git("push", "-q", "--force", "origin", "HEAD:fix/one")
	return commit
}

type pushRunner struct{ w *world }

func (p pushRunner) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	w := p.w
	if w.hold != nil {
		return nil, nil, -1, w.hold
	}
	out, stderr, code, err := gitwatch.ExecRunner{Dir: w.repo.work}.Run(ctx, name, args...)
	if err == nil && code == 0 {
		w.pushes = append(w.pushes, w.repo.remote())
		w.onPush()
		err = w.pushErr
	}
	return out, stderr, code, err
}

func (w *world) Read(context.Context) (PullRequest, []gitwatch.Finding, error) {
	w.reads++
	if w.onRead != nil {
		w.onRead(w.reads)
	}
	if w.readErrs > 0 {
		w.readErrs--
		return PullRequest{}, nil, errors.New("HTTP 502")
	}
	pr := w.pr
	if pr.Head == "" {
		pr.Head = w.repo.remote()
	}
	if w.partial[0] <= w.reads && w.reads <= w.partial[1] {
		pr.Complete, pr.Notes = false, "a part is missing"
		return pr, nil, nil
	}
	return pr, slices.Clone(w.findings), nil
}

func (w *world) Run(_ context.Context, task Task) (Answer, error) {
	w.tasks = append(w.tasks, task)
	return w.work(task)
}

func (w *world) Reasons(_ context.Context, base, head, commit string) ([]string, error) {
	if head != w.repo.remote() || commit != w.repo.in(w.git.Dir, "rev-parse", "HEAD") {
		w.t.Errorf("the check got head %q and commit %q", head, commit)
	}
	w.bases = append(w.bases, base)
	if w.reasons == nil {
		return nil, nil
	}
	return w.reasons(commit), nil
}

func (w *world) Empty(ctx context.Context, base, commit string) (bool, error) {
	return prready.Empty(ctx, gitwatch.ExecRunner{Dir: w.git.Dir}, base, commit)
}

func (w *world) Entries() ([]Entry, error) { return w.entries, nil }
func (w *world) Append(e Entry) error {
	if w.onAppend != nil {
		if err := w.onAppend(e); err != nil {
			return err
		}
	}
	w.entries = append(w.entries, e)
	return nil
}

// follow runs one follow over the world, as one start of the command.
func (w *world) follow() Result {
	w.t.Helper()
	res, err := Follow(context.Background(), w.options())
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func (w *world) options() Options {
	head := w.pr.Head
	if head == "" {
		head = w.repo.remote()
	}
	return Options{Head: head, Branch: "fix/one", Source: w, Check: w, Worker: w, Git: w.git, Log: w, Item: "feat-11111111", Deadline: w.clock.T.Add(time.Hour), Clock: w.clock,
		Say: func(line string) { w.said = append(w.said, line) }}
}

// want checks how a follow ended and how many pushes arrived.
func (w *world) want(res Result, stop Stop, pushes int) {
	w.t.Helper()
	if res.Stop != stop || len(w.pushes) != pushes {
		w.t.Errorf("stopped with %q (%s) after %d pushes; want %q after %d\n%s", res.Stop, res.Reason, len(w.pushes), stop, pushes, w.talk())
	}
}

func (w *world) talk() string { return strings.Join(w.said, "\n") }

func (w *world) events() string {
	var out []string
	for _, e := range w.entries {
		out = append(out, e.Event)
	}
	return strings.Join(out, " ")
}

// commits are the subjects of the pull request's commits, newest first.
func (w *world) commits() string {
	return strings.ReplaceAll(w.repo.in(w.repo.origin, "log", "--format=%s", "main..fix/one"), "\n", ", ")
}

// swap exchanges two folders.
func swap(t *testing.T, a, b string) {
	t.Helper()
	for _, step := range [][2]string{{a, a + ".tmp"}, {b, a}, {a + ".tmp", b}} {
		if err := os.Rename(step[0], step[1]); err != nil {
			t.Fatal(err)
		}
	}
}
