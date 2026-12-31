package session

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// startedAt spawns a worktree worker at a set time, with its session started.
func startedAt(t *testing.T, e *env, name, session string, at time.Time) Spawned {
	t.Helper()
	e.deps.Now = func() time.Time { return at }
	s, err := Spawn(context.Background(), e.deps, e.wtOpts(name))
	if err != nil {
		t.Fatal(err)
	}
	e.event(s.Run, session, runstore.KindSessionStart)
	return s
}

func stopRow(t *testing.T, e *env, s Spawned) {
	t.Helper()
	if closed, err := closeWorkerRow(e.deps, s.Run, delegationledger.EndStop); err != nil || !closed {
		t.Fatalf("close %s: closed=%v err=%v", s.Run, closed, err)
	}
}

// When a new independent worker reuses an old worker's worktree folder and
// switches branches, only that run and its resumes follow the folder's live
// branch; the older run falls back to its recorded branch and keeps its PR.
func TestList_ReusedWorktreeFolderOwnsLiveBranch(t *testing.T) {
	e, _ := gitEnv(t)
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var asked []string
	e.deps.PRStates = func(_ context.Context, branches []string) (map[string][]PullRequest, error) {
		asked = append([]string(nil), branches...)
		sort.Strings(asked)
		return map[string][]PullRequest{
			"delegate/w1": {{State: PRApproved, CreatedAt: t1.Add(time.Minute)}},
			"fix/second":  {{State: PROpen, CreatedAt: t1.Add(time.Hour + time.Minute)}},
		}, nil
	}
	first := startedAt(t, e, "w1", "sid-first", t1)
	stopRow(t, e, first)
	gitIn(t, e.dir, "worktree", "remove", "--force", first.Worktree)
	gitIn(t, e.dir, "branch", "-D", "delegate/w1")

	second := startedAt(t, e, "w1", "sid-second", t1.Add(time.Hour))
	if second.Worktree != first.Worktree {
		t.Fatalf("worktree %q, want reused %q", second.Worktree, first.Worktree)
	}
	gitIn(t, second.Worktree, "switch", "-q", "-c", "fix/second")
	stopRow(t, e, second)
	e.deps.Now = func() time.Time { return t1.Add(2 * time.Hour) }
	resumed, _ := resume(t, e, e.resumeOpts("w1-resumed"), "w1")
	e.event(resumed.Run, "sid-resumed", runstore.KindSessionStart)

	if _, err := List(context.Background(), e.deps, true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"delegate/w1", "fix/second"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %v, want %v", asked, want)
	}
	for _, want := range []struct {
		run   string
		pr    PRState
		group Group
	}{
		{first.Run, PRApproved, GroupLanding},
		{second.Run, PROpen, GroupReadyForReview},
		{resumed.Run, PROpen, GroupReadyForReview},
	} {
		if got, ok := ReadObserved(e.runFolder(want.run)); !ok || got.PR != want.pr || got.Group != want.group {
			t.Errorf("run %s saved %+v ok=%v, want %s/%s", want.run, got, ok, want.pr, want.group)
		}
	}
}
