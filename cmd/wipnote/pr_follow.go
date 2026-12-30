package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prfollow"
)

const prFollowLong = `Follow a pull request in the foreground until it is ready, merged or closed, or
--timeout passes. Without an argument it takes the one open pull request of the branch
that is checked out here. With several, name one by its number. Each finding goes to
one Claude worker at a time. The findings are those of 'wipnote pr needs': failed or
cancelled checks, open review threads and a conflict with the base. While a part of
them cannot be read, the follow reads again. It then starts no worker, pushes nothing
and is not ready.

Before each push, wipnote checks the commit by the rules of 'wipnote pr open', with the
same settings. A finding that the pull request had before does not stop a push, also when
its file has another name now. One more credential, item id or path in your home folder
does: another one, a copy, or one that comes back. A folded fix may bring back one that
the base branch holds, as long as the files then have no more of it than the base. A
commit on top may not. Nobody reads the commit before the push, so text that only looks
like a credential, or a token in a test file, stops it too. Any other home folder path is
a notice and stops nothing. The description is not checked. What the check finds goes
into the brief of the next attempt. A fix that leaves the pull request without a change
is not pushed and waits for you. wipnote's own store does not count as a change. wipnote
does not check that the worker ran the tests; the checks of the pull request do that.

The worker commits in a worktree of its own, made new for each attempt at the pull
request's newest commit. No code in your checkout changes. The notes go to wipnote's store,
which can be a folder of your checkout. wipnote folds the fix into the
commit it belongs to and pushes with a lease. That rewrites commits, so your local branch
has then diverged from the pull request and is not only behind it. The line about the push
names the old and the new head. In these cases the fix is a new commit on top instead,
checked alone, no commit that was there changes, and your local branch is only behind:
  - a person has reviewed the pull request
  - another open pull request has the same head branch, or GitHub does not say whether
    one has
  - the branch has a merge commit
  - that commit, or one after it, has another author or committer than the identity git
    uses here; a Co-authored-by line does not count
For a commit on top, the rules commit-count, fix-commit and file-twice do not look at the
commits before it, so 'wipnote pr open' can ask for a fold or an --override later.
A worker may never add a merge commit.

Right before the push wipnote reads the pull request and its base again. It pushes only
when the finding is still open and the head is still the one it read. When the base moved,
it checks the commit against the new one first. When the base already has the head, it
stops. When --timeout or Ctrl-C ends it, wipnote takes up to 15 seconds more: to see
whether a push that was running arrived, and to clean up.

A finding gets three attempts, then it waits for you. So does one the worker calls
wrong, one with a fix that may not be pushed, one from somebody without write access, a
review thread that is too long for the worker's brief, and one with a pushed fix, until
you resolve it. A conflict with the base branch
always waits for you and gets no worker, because resolving it can lose work. The follow
goes on with the other findings. When all that is left waits for you and no check is
running, it stops with exit code 1 and one line for each. Each start and each push first
gives the checks 2 minutes to register, so a follow of a green pull request takes about 2
minutes. The state is kept as notes on the work item, so a later run goes on from there.
That is the item that is recorded for the branch, else --work-item, else the id in the
branch name or in the title. The first start records it. A fix that passed the checks in
this clone and was not pushed is checked again and pushed then, when the pull request
still has the same head and base branch and the finding is still open.

When somebody else pushes, also right after the start, or renames the branch, the follow
stops. Starting it again accepts that as the new start, so look at it first. One follow at
a time runs per head branch and per pull request, but that lock covers one clone and
its worktrees, not a second clone.

The text of a finding goes into the worker's brief, and so to the worker's provider. On
this machine other programs can see it in the worker's command line while it runs. The
delegate keeps it in the local run folder, which 'wipnote delegate view <run>' shows.
Credentials that wipnote recognizes are masked.

It never merges, approves, comments or resolves a thread. The worker gets no
GitHub login, its git cannot push, and Claude's sandbox is on where the computer has one.
A branch name may hold letters, digits and the characters _ . / @ # + = and -, so that
it means nothing to a shell. A follow does not start while the URL of a git remote
holds a password, a token, a query or a fragment. All this guards against mistakes. It is no security boundary: the
worker runs as you.

"ready" means that no finding is open and no check is running. 'wipnote pr ready' still
wants a passing review of the files as they are now.

Exit codes: 0 ready, merged or closed
            1 stopped: you have to do something first, and the last line says what
            2 timeout
            3 not available: 3 failed reads in a row, or gh is missing or signed out
            130 interrupted`

// prFollowEnv is what a follow reaches outside this process; tests fake it.
type prFollowEnv struct {
	reads, pushes gitwatch.Runner
	clock         gitwatch.Clock
	out, errOut   io.Writer
}

func (e prFollowEnv) say(line string) {
	fmt.Fprintf(e.out, "%s %s\n", e.clock.Now().Format(time.TimeOnly), line)
}

func prFollowCmd() *cobra.Command {
	var workItem string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "follow [pr|branch]",
		Short: "Send each finding of a pull request to a worker and push its fix, until it is ready",
		Long:  prFollowLong,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			paths.ClearGitLocation()
			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			env := prFollowEnv{reads: gitwatch.ExecRunner{}, pushes: gitwatch.ExecRunner{Timeout: timeout},
				clock: gitwatch.RealClock{}, out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr()}
			code, err := runPRFollow(ctx, env, strings.Join(args, ""), workItem, timeout)
			cancel()
			if err == nil && code != 0 {
				os.Exit(code)
			}
			return err
		},
	}
	cmd.Flags().StringVar(&workItem, "work-item", "", "Work item that keeps the state (default: the one recorded for the branch, else the id in its name or in the title)")
	cmd.Flags().DurationVar(&timeout, "timeout", gitwatch.DefaultWatchTimeout, "Stop following after this long (exit 2)")
	return cmd
}

// runPRFollow follows arg and returns the exit code. Ctrl-C is a code, not an
// error. Everything it prints or returns is masked here.
func runPRFollow(ctx context.Context, env prFollowEnv, arg, workItem string, timeout time.Duration) (int, error) {
	if timeout <= 0 {
		return 0, fmt.Errorf("--timeout must be positive")
	}
	env.out, env.errOut = prfollow.MaskWriter{W: env.out}, prfollow.MaskWriter{W: env.errOut}
	deadline := env.clock.Now().Add(timeout)
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := followPR(limited, env, arg, workItem, deadline)
	if limited.Err() != nil && errors.Is(err, context.DeadlineExceeded) {
		err = prfollow.TimedOut
	}
	var end *prfollow.Result
	if errors.As(err, &end) { // a read before the follow ended it
		res, err = *end, nil
	}
	switch {
	case ctx.Err() != nil:
		return ciWatchInterrupted, nil
	case err != nil:
		return 0, errors.New(gitwatch.Mask(err.Error()))
	}
	env.say(string(res.Stop) + ": " + res.Reason)
	return prFollowExit(res.Stop), nil
}

func followPR(ctx context.Context, env prFollowEnv, arg, workItem string, deadline time.Time) (prfollow.Result, error) {
	gate := &prfollow.Gate{Reads: env.reads, Pushes: env.pushes}
	o, release, err := prFollowOptions(ctx, env, gate, arg, workItem)
	if err != nil {
		return prfollow.Result{}, err
	}
	defer release()
	o.Deadline, o.Clock = deadline, env.clock
	return prfollow.Follow(ctx, o)
}

func prFollowExit(s prfollow.Stop) int {
	switch s {
	case prfollow.StopReady, prfollow.StopMerged, prfollow.StopClosed:
		return 0
	case prfollow.StopTimeout:
		return gitwatch.WatchTimeout
	case prfollow.StopUnavailable:
		return gitwatch.WatchNotAvailable
	}
	return 1
}

// prFollowOptions finds the pull request, its repository and the work item,
// opens the gate for the one branch, and takes the pull request's lock.
func prFollowOptions(ctx context.Context, env prFollowEnv, gate *prfollow.Gate, arg, workItem string) (prfollow.Options, func(), error) {
	var none prfollow.Options
	number, pull, err := findPull(ctx, env, gate, arg)
	if err != nil {
		return none, nil, err
	}
	if err := prPullRequest(pull).Pushable(); err != nil {
		return none, nil, err
	}
	if pull.Fork {
		return none, nil, fmt.Errorf("#%d comes from another repository, and wipnote pushes only to its own", number)
	}
	if _, err := exec.LookPath("claude"); err != nil {
		return none, nil, fmt.Errorf("a follow needs Claude Code for its workers: %w", err)
	}
	url, remotes, err := prfollow.Destination(ctx, gate, pull.CloneURL)
	if err != nil {
		return none, nil, err
	}
	place, err := findPRFollowPlace(ctx, gate, pull)
	if err != nil {
		return none, nil, err
	}
	if err := gate.Allow(prfollow.Target{Branch: pull.Branch, URL: url, Dir: place.dir}); err != nil {
		return none, nil, err
	}
	check, err := newPRCheck(place, pull.Branch, env.say)
	if err != nil {
		return none, nil, err
	}
	item, err := prFollowItem(filepath.Dir(place.store), pull, workItem)
	if err != nil {
		return none, nil, err
	}
	release, err := lockPRFollow(place.gitDir, pull.Number, pull.Branch)
	if err != nil {
		return none, nil, err
	}
	env.say(fmt.Sprintf("following #%d on %s, state on %s", number, pull.Branch, item))
	return prfollow.Options{
		Source: &prSource{runner: gate, number: number}, Check: check, Git: prfollow.Git{Runner: gate, URL: url, Dir: place.dir}, Log: noteLog{item: item}, Item: item, Head: pull.Head, Branch: pull.Branch, Say: env.say,
		Worker: &prWorker{store: place.store, dir: place.dir, item: item, errOut: env.errOut, say: env.say,
			env: prfollow.WorkerEnv(os.Environ(), remotes, place.dir+"-no-login"), host: prfollow.Host(url)},
	}, release, nil
}

// prFollowItem is the work item that keeps the state: the one recorded for the
// branch, as for wipnote pr open and ready. Without a record it is flag, else
// the id in the branch name, else the one in the title, and is recorded now.
// The attempts are kept on the item, so a later start must find the same one.
func prFollowItem(owner string, pull *gitwatch.Pull, flag string) (string, error) {
	item, err := gitlink.Adopt(owner, pull.Branch, "")
	if err != nil || item != "" && flag == "" {
		return item, err
	}
	named := flag
	if named == "" {
		named = gitwatch.WorkItemID(pull.Branch, pull.Title)
	}
	if named == "" {
		return "", fmt.Errorf("no work item is recorded for the branch %s, and neither its name nor the title of #%d names one; pass --work-item <id>", pull.Branch, pull.Number)
	}
	err = withNoteItem(named, func(_ *workitem.Collection, id string) error { named = id; return nil })
	if err != nil {
		return "", fmt.Errorf("keep the state on %s: %w", named, err)
	}
	if item, err = gitlink.Adopt(owner, pull.Branch, named); err != nil {
		return "", err
	}
	if item != named {
		return "", fmt.Errorf("the branch %s belongs to %s, and --work-item names %s; leave --work-item out", pull.Branch, item, named)
	}
	return item, nil
}

// findPull reads the pull request that arg names: a number, or the branch with
// one open pull request. Without arg that is the branch checked out here. It
// never chooses between several, because a follow writes.
func findPull(ctx context.Context, env prFollowEnv, gate *prfollow.Gate, arg string) (number int, p *gitwatch.Pull, err error) {
	number, notANumber := strconv.Atoi(arg)
	branch := arg
	if arg == "" {
		if branch, err = (prfollow.Git{Runner: gate}).CurrentBranch(ctx); err != nil {
			return 0, p, err
		}
	}
	open, all := []int{number}, true
	err = prfollow.Retry(ctx, env.clock, env.say, func() (err error) {
		if notANumber != nil {
			if open, all, err = gitwatch.OpenBranchPRs(ctx, gate, branch); err != nil || len(open) != 1 {
				return err
			}
		}
		pr, err := gitwatch.FetchPR(ctx, gate, open[0])
		if err != nil {
			return err
		}
		gate.From(pr.URL)
		p, err = gitwatch.FetchPull(ctx, gate, *pr)
		return err
	})
	switch {
	case err != nil:
		return 0, p, err
	case !all:
		return 0, p, fmt.Errorf("branch %s: GitHub returned a full page of pull requests, so it is not certain which one is meant. Name it by its number", branch)
	case len(open) > 1:
		return 0, p, fmt.Errorf("branch %s has several open pull requests; name one by its number: %v", branch, open)
	case len(open) == 0:
		return 0, p, fmt.Errorf("branch %s has no open pull request", branch)
	}
	return open[0], p, nil
}

// prFollowPlace is where a follow works: its worktree, the clone's git folder and
// the store.
type prFollowPlace struct{ dir, gitDir, store string }

func findPRFollowPlace(ctx context.Context, gate *prfollow.Gate, pull *gitwatch.Pull) (prFollowPlace, error) {
	out, stderr, code, err := gate.Run(ctx, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return prFollowPlace{}, err
	}
	gitDir := strings.TrimSpace(string(out))
	if code != 0 || gitDir == "" {
		return prFollowPlace{}, fmt.Errorf("run this in a clone of the pull request's repository: %s", strings.TrimSpace(string(stderr)))
	}
	// Outside the repository, so no tool there finds a second copy of the code.
	dir, err := projectRuntimeCachePath(gitDir, "pr-follow", fmt.Sprintf("pr-%d", pull.Number))
	if err != nil {
		return prFollowPlace{}, err
	}
	store, err := findWipnoteDir()
	return prFollowPlace{dir: dir, gitDir: gitDir, store: store}, err
}

// lockPRFollow makes sure one follow runs per head branch and per pull request.
// Two pull requests can share a branch, and two follows would push over each
// other. After a rename one pull request has two branches and still one worktree.
func lockPRFollow(gitDir string, number int, branch string) (release func(), err error) {
	var held []*os.File
	release = func() {
		for _, f := range held {
			_ = f.Close() // this gives the lock up
		}
	}
	for name, what := range map[string]string{
		// A branch name can hold a slash, so the lock has a hash of it.
		fmt.Sprintf("%x", sha256.Sum256([]byte(branch))): "the branch " + branch,
		fmt.Sprintf("pr-%d", number):                     fmt.Sprintf("pull request #%d", number),
	} {
		f, err := os.OpenFile(filepath.Join(gitDir, "wipnote-pr-follow-"+name+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			release()
			return nil, err
		}
		held = append(held, f)
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			release()
			return nil, fmt.Errorf("another wipnote pr follow is running for %s", what)
		}
	}
	return release, nil
}

// noteLog keeps the follow's state as notes on the work item.
type noteLog struct{ item string }

func (l noteLog) Entries() ([]prfollow.Entry, error) {
	notes, err := readNotes(l.item)
	if err != nil {
		return nil, err
	}
	var out []prfollow.Entry
	for _, n := range notes {
		if e, ok := prfollow.ParseEntry(n.Text); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (l noteLog) Append(e prfollow.Entry) error { return addNote(l.item, "decided", e.String(), false) }
