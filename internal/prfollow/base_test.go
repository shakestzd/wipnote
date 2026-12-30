package prfollow

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// Another base branch is another set of commits, so that holds for every fix.
func TestAnotherBaseBranchStartsOver(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.repo.git("push", "-q", "origin", "main:release")
	w.onRead = func(read int) {
		if read == 2 {
			w.pr.Base = "release"
		}
	}
	w.want(w.follow(), StopReady, 1)
	if len(w.tasks) != 2 {
		t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
	}
}

// The commit was judged against a base that is an old one now.
func TestAMovedBaseIsJudgedAgain(t *testing.T) {
	t.Parallel()
	each(t, map[string]bool{"it still holds": true, "it does not": false}, func(t *testing.T, holds bool) {
		w := newWorld(t, threadFinding)
		w.onRead = func(read int) {
			if read == 2 {
				w.moveMain()
			}
		}
		w.reasons = func(string) []string {
			if holds || len(w.bases) != 2 {
				return nil
			}
			return []string{"broken on the new base"}
		}
		w.want(w.follow(), StopReady, 1)
		now := w.repo.in(w.repo.origin, "rev-parse", "main")
		if len(w.bases) < 2 || w.bases[0] == now || w.bases[1] != now {
			t.Errorf("judged against %q, want the old base and then %s", w.bases, now)
		}
		if again := len(w.tasks) == 2 && strings.Contains(w.tasks[1].Brief, "broken on the new base"); again == holds {
			t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
		}
	})
}

// movedBy runs do right before the first command that has word.
type movedBy struct {
	gitwatch.Runner
	word string
	do   func()
}

func (m *movedBy) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if m.do != nil && slices.Contains(args, m.word) {
		do := m.do
		m.do = nil
		do()
	}
	return m.Runner.Run(ctx, name, args...)
}

// The pull request is read after the last fetch, which can take long.
func TestAReviewDuringASlowFetchKeepsTheCommits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		do     func(*world)
		pushes int
	}{
		"a review":          {func(w *world) { w.pr.Keep = "a person reviewed" }, 1}, // a new fix, on top
		"a resolved thread": {func(w *world) { w.findings = nil }, 0},
	} {
		w := newWorld(t, threadFinding)
		before := w.repo.remote()
		w.reasons = func(string) []string { // the fetches after the check of the fix are slow
			w.git.Runner = &movedBy{w.git.Runner, "fetch", func() { c.do(w) }}
			w.reasons = nil
			return nil
		}
		// The follow has a copy of w.git, so it gets the runner through this one.
		o := w.options()
		o.Git.Runner = runnerOf(func() gitwatch.Runner { return w.git.Runner })
		res, err := Follow(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		w.want(res, StopReady, c.pushes)
		if w.repo.in(w.repo.origin, "merge-base", before, "fix/one") != before {
			t.Errorf("%s: the commits were rewritten\n%s", name, w.talk())
		}
		if refs := w.repo.git("for-each-ref", checkedRefs); refs != "" {
			t.Errorf("%s: a fix that is not pushed keeps its mark: %s", name, refs)
		}
	}
}

// runnerOf looks the runner up for each command.
type runnerOf func() gitwatch.Runner

func (r runnerOf) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	return r().Run(ctx, name, args...)
}

// The base moves between the look at it and its fetch. What was fetched counts.
func TestABaseThatMovesDuringTheFetchIsJudgedAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	gate := w.git.Runner.(*Gate)
	w.onRead = func(read int) {
		if read == 2 {
			gate.Reads = &movedBy{gate.Reads, "fetch", w.moveMain}
		}
	}
	w.want(w.follow(), StopReady, 1)
	if now := w.repo.in(w.repo.origin, "rev-parse", "main"); len(w.bases) != 2 || w.bases[1] != now {
		t.Errorf("judged against %q, want %s last", w.bases, now)
	}
}

// The files of the base moved on, and the fix still takes back all there is.
func TestAFixThatLeavesNothingBehindAMovedBase(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.pr.Keep = "a person reviewed"
	w.moveMain()
	w.work = func(Task) (Answer, error) {
		w.repo.in(w.git.Dir, "rm", "-q", "one.txt")
		w.repo.in(w.git.Dir, "commit", "-q", "-m", "take it back")
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopPerson, 0)
	if !strings.Contains(w.talk(), "leaves no change") {
		t.Errorf("said:\n%s", w.talk())
	}
}

// The base got the same change meanwhile, or only wipnote's records are left.
func TestAFixWithTheFilesOfTheBaseWaitsForThePerson(t *testing.T) {
	t.Parallel()
	each(t, map[string]bool{"the base has it": false, "only the store is left": true}, func(t *testing.T, store bool) {
		w := newWorld(t, threadFinding)
		if store {
			if err := os.Mkdir(filepath.Join(w.repo.work, ".wipnote"), 0o755); err != nil {
				t.Fatal(err)
			}
			w.repo.commit(".wipnote/x.html", "record")
			w.repo.git("push", "-q", "origin", "fix/one")
			w.pr.Keep = "a person reviewed"
			w.work = func(Task) (Answer, error) {
				w.repo.in(w.git.Dir, "rm", "-q", "one.txt")
				w.repo.in(w.git.Dir, "commit", "-q", "-m", "take it back")
				return Answer{Verdict: Fixed}, nil
			}
		} else {
			w.onRead = func(read int) {
				if read == 2 {
					w.repo.git("checkout", "-q", "main")
					w.repo.commit("one.txt", "fixed")
					w.repo.git("push", "-q", "origin", "main")
				}
			}
		}
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != 1 || !strings.Contains(w.talk(), "leaves no change") {
			t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
		}
	})
}

// Somebody took the pull request's commits into the base, and GitHub still
// calls it open. A push would add to a branch that is merged.
func TestAHeadThatIsInTheBaseStopsTheFollow(t *testing.T) {
	t.Parallel()
	each(t, map[string]int{"before a worker": 1, "before the push": 2}, func(t *testing.T, at int) {
		w := newWorld(t, threadFinding)
		w.onRead = func(read int) {
			if read == at {
				w.repo.in(w.repo.origin, "update-ref", "refs/heads/main", w.repo.remote())
			}
		}
		res := w.follow()
		w.want(res, StopMerged, 0)
		if len(w.tasks) != at-1 || strings.Contains(res.Reason, "The fix was not pushed") != (at == 2) {
			t.Errorf("%d workers, reason %q", len(w.tasks), res.Reason)
		}
	})
}

// A fix that takes back all of the pull request is not wipnote's to publish.
func TestAFixThatLeavesNothingWaitsForThePerson(t *testing.T) {
	t.Parallel()
	each(t, map[string]bool{"folded": false, "on top": true}, func(t *testing.T, reviewed bool) {
		w := newWorld(t, threadFinding)
		if reviewed {
			w.pr.Keep = "a person reviewed"
		}
		w.work = func(Task) (Answer, error) {
			w.repo.in(w.git.Dir, "rm", "-q", "one.txt")
			if reviewed {
				w.repo.in(w.git.Dir, "commit", "-q", "-m", "take it back")
			} else {
				w.repo.in(w.git.Dir, "commit", "-q", "--fixup=HEAD")
			}
			return Answer{Verdict: Fixed}, nil
		}
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != 1 || w.events() != "attempt refused" || !strings.Contains(w.talk(), "leaves no change") {
			t.Errorf("%d workers, events %q\n%s", len(w.tasks), w.events(), w.talk())
		}
	})
}

// commitAs is a commit that who made, by the committer too unless it is empty.
func (w *world) commitAs(name, author, committer string) string {
	w.repo.write(name, name)
	w.repo.git("add", name)
	args := []string{"commit", "-q", "-m", "add " + name, "--author", author + " <" + strings.ToLower(author) + "@example.test>"}
	if committer != "" {
		args = append([]string{"-c", "committer.name=" + committer, "-c", "committer.email=" + committer + "@example.test"}, args...)
	}
	w.repo.git(args...)
	return w.repo.git("rev-parse", "HEAD")
}

// No commit of another person ever changes its id: a fix folds only into the
// person's own commits above the last one of somebody else.
func TestAnotherPersonsCommitIsNeverRewritten(t *testing.T) {
	t.Parallel()
	type testCase struct {
		theirs  [2]string // author and committer of the second commit
		own     bool      // the person has a third commit
		worker  []string  // the worker's commit
		commits string    // empty: nothing is pushed
	}
	mallory := [2]string{"mallory", "mallory"}
	plain := []string{"-m", "fix it"}
	each(t, map[string]testCase{
		"theirs is the newest":     {mallory, false, plain, "fix it, add two.txt, add one.txt"},
		"only the author":          {[2]string{"mallory", ""}, false, plain, "fix it, add two.txt, add one.txt"},
		"only the committer":       {[2]string{"Test", "mallory"}, false, plain, "fix it, add two.txt, add one.txt"},
		"into an own one above":    {mallory, true, []string{"--fixup=HEAD"}, "add three.txt, add two.txt, add one.txt"},
		"on top of an own one":     {mallory, true, plain, "fix it, add three.txt, add two.txt, add one.txt"},
		"into theirs":              {mallory, true, []string{"--fixup=HEAD~1"}, ""},
		"into an own one below it": {mallory, true, []string{"--fixup=HEAD~2"}, ""},
	}, func(t *testing.T, c testCase) {
		w := newWorld(t, threadFinding)
		theirs := w.commitAs("two.txt", c.theirs[0], c.theirs[1])
		if c.own {
			w.repo.commit("three.txt", "three")
		}
		w.repo.git("push", "-q", "origin", "fix/one")
		w.work = func(task Task) (Answer, error) {
			if strings.Contains(task.Brief, "--fixup") != c.own || c.own != strings.Contains(task.Brief, "git log "+theirs+"..HEAD") {
				t.Errorf("the brief must offer a fixup only for the commits after %s:\n%s", theirs, task.Brief)
			}
			w.repo.change(w.git, "three.txt", "fixed", c.worker...)
			return Answer{Verdict: Fixed}, nil
		}
		if c.commits == "" {
			w.want(w.follow(), StopPerson, 0)
			return
		}
		w.want(w.follow(), StopReady, 1)
		if ids := w.repo.in(w.repo.origin, "rev-list", "main..fix/one"); w.commits() != c.commits || !strings.Contains(ids, theirs) {
			t.Errorf("the pull request has %s, and their commit %s must be one of\n%s", w.commits(), theirs, ids)
		}
	})
}

// A push goes to the branch that was named at the start, and so does the lock.
// The old name can still be there, at the same commit.
func TestARenamedBranchStopsTheFollow(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.onRead = func(read int) {
		if read == 2 {
			w.pr.Branch = "renamed"
		}
	}
	w.want(w.follow(), StopBranch, 0)
	if len(w.pushes) != 0 {
		t.Errorf("pushed %v\n%s", w.pushes, w.talk())
	}
}
