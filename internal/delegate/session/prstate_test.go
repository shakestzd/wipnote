package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// prWorker spawns a worker whose session started, so list reads it as ready,
// and records a checkout of its own on delegate/<name>.
func prWorker(t *testing.T, e *env, name string) Spawned {
	t.Helper()
	s := e.spawn(name)
	e.event(s.Run, "sid-"+name, runstore.KindSessionStart)
	dir := t.TempDir()
	if _, err := UpdateInfo(e.runFolder(s.Run), func(i *Info) {
		i.Worktree, i.Branch = dir, WorktreeBranch(name)
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

// prReader answers every lookup from prs and keeps the branches asked for.
func prReader(prs map[string]PRState, asked *[][]string) func(context.Context, []string) (map[string][]PullRequest, error) {
	return func(_ context.Context, branches []string) (map[string][]PullRequest, error) {
		got := append([]string(nil), branches...)
		sort.Strings(got)
		*asked = append(*asked, got)
		out := map[string][]PullRequest{}
		for branch, state := range prs {
			out[branch] = []PullRequest{{State: state, CreatedAt: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}}
		}
		return out, nil
	}
}

func listed(t *testing.T, e *env, all bool) map[string]Row {
	t.Helper()
	rows, err := List(context.Background(), e.deps, all)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Row{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	return byName
}

// treeGroup is the group tree shows for run. Tree must not look: a lookup
// fails the test.
func treeGroup(t *testing.T, e *env, run string) Group {
	t.Helper()
	d := e.deps
	d.PRStates = func(context.Context, []string) (map[string][]PullRequest, error) {
		t.Error("tree looked up pull requests")
		return nil, nil
	}
	nodes, err := Tree(d, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		for _, r := range n.Runs {
			if r.Run == run {
				return r.Group
			}
		}
	}
	t.Fatalf("tree lacks %s", run)
	return ""
}

// list puts a worker in the group its branch's pull request calls for, with
// one lookup, and a busy worker stays Working whatever its pull request says.
// Tree shows the same groups from the kept copy.
func TestList_GroupFollowsPullRequest(t *testing.T) {
	e := newEnv(t)
	want := map[string]Group{
		"approved": GroupLanding, "queued": GroupLanding, "open": GroupReadyForReview,
		"merged": GroupResolved, "busy": GroupWorking, "none": GroupIdle,
	}
	runs := map[string]string{}
	for name := range want {
		s := prWorker(t, e, name)
		runs[name] = s.Run
		if name == "busy" {
			e.event(s.Run, "sid-busy", runstore.KindPrompt)
		}
	}
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{
		"delegate/approved": PRApproved, "delegate/queued": PRQueued, "delegate/open": PROpen,
		"delegate/merged": PRMerged, "delegate/busy": PROpen,
	}, &asked)
	rows := listed(t, e, false)
	for name, g := range want {
		if r := rows[name]; r.Group != g {
			t.Errorf("%s (%s): group %q, want %q", name, r.State, r.Group, g)
		}
		if g2 := treeGroup(t, e, runs[name]); g2 != g {
			t.Errorf("tree: %s: group %q, want %q", name, g2, g)
		}
	}
	if len(asked) != 1 || len(asked[0]) != len(want) {
		t.Errorf("lookups %v, want one for %d branches", asked, len(want))
	}
}

// A run with no checkout of its own works on its caller's branch, so list
// does not guess: nothing is looked up for it. A worker that moved its
// checkout to another branch is looked up by that branch.
func TestList_PullRequestBranchIsTheRunsOwn(t *testing.T) {
	e, _ := gitEnv(t)
	e.spawn("shared")
	moved, err := Spawn(context.Background(), e.deps, e.wtOpts("moved"))
	if err != nil {
		t.Fatal(err)
	}
	e.event(moved.Run, "sid-moved", runstore.KindSessionStart)
	gitIn(t, moved.Worktree, "switch", "-q", "-c", "fix/real")
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"fix/real": PRApproved, "main": PRApproved}, &asked)
	rows := listed(t, e, false)
	if !reflect.DeepEqual(asked, [][]string{{"fix/real"}}) {
		t.Errorf("asked for %v, want only fix/real", asked)
	}
	if g := rows["moved"].Group; g != GroupLanding {
		t.Errorf("moved: group %q", g)
	}
	if r := rows["shared"]; r.PR != PRNone || r.Group == GroupLanding {
		t.Errorf("shared: %+v", r)
	}
	// Other side: a detached checkout is on no branch, so the recorded one counts.
	gitIn(t, moved.Worktree, "switch", "-q", "--detach")
	asked = nil
	listed(t, e, false)
	if !reflect.DeepEqual(asked, [][]string{{"delegate/moved"}}) {
		t.Errorf("detached: asked for %v", asked)
	}
	// A leftover folder that is no checkout any more sits in the caller's
	// repository, whose branch is not the worker's.
	if err := os.Remove(filepath.Join(moved.Worktree, ".git")); err != nil {
		t.Fatal(err)
	}
	asked = nil
	listed(t, e, false)
	if !reflect.DeepEqual(asked, [][]string{{"delegate/moved"}}) {
		t.Errorf("leftover folder: asked for %v", asked)
	}
}

// A failed lookup leaves each row its state's own group and does not erase
// what an earlier list kept. The lookup carries a deadline.
func TestList_PullRequestsNotRead(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PRApproved}, &asked)
	if r := listed(t, e, false)["w1"]; r.Group != GroupLanding || r.PR != PRApproved {
		t.Fatalf("row %+v", r)
	}
	e.deps.PRStates = func(ctx context.Context, _ []string) (map[string][]PullRequest, error) {
		if end, ok := ctx.Deadline(); !ok || time.Until(end) > 10*time.Second {
			t.Errorf("lookup deadline %v (set: %v), want at most 10s away", end, ok)
		}
		return nil, errors.New("gh is not signed in")
	}
	if r := listed(t, e, false)["w1"]; r.Group != GroupIdle || r.PR != PRNone {
		t.Errorf("not read: row %+v, want the state's own group", r)
	}
	if g := treeGroup(t, e, s.Run); g != GroupLanding {
		t.Errorf("tree lost the kept state: %q", g)
	}
	// Other side: a lookup that finds no pull request does clear the copy.
	e.deps.PRStates = prReader(nil, &asked)
	listed(t, e, false)
	if g := treeGroup(t, e, s.Run); g != GroupIdle {
		t.Errorf("tree after the pull request went: %q", g)
	}
}

// Closing a worker rewrites its kept copy with its last state and group, so
// tree and the orchestra pane show a stopped worker's pull request. list
// --all then follows that pull request on.
func TestList_ClosedRunKeepsPullRequestGroup(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PRQueued}, &asked)
	listed(t, e, false)
	if closed, err := closeWorkerRow(e.deps, s.Run, delegationledger.EndStop); err != nil || !closed {
		t.Fatalf("closed %v err %v", closed, err)
	}
	if g := treeGroup(t, e, s.Run); g != GroupLanding {
		t.Errorf("tree: closed run's group %q", g)
	}
	got, ok := ReadObserved(e.runFolder(s.Run))
	if !ok || got.State != StateEnded || got.PR != PRQueued || got.Group != GroupLanding {
		t.Errorf("kept copy %+v ok=%v", got, ok)
	}
	e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PROpen}, &asked)
	if r := listed(t, e, true)["w1"]; r.Group != GroupReadyForReview {
		t.Errorf("list --all: %+v", r)
	}
	if g := treeGroup(t, e, s.Run); g != GroupReadyForReview {
		t.Errorf("tree after list --all: %q", g)
	}
}

func TestList_StopDuringPRLookup(t *testing.T) {
	for _, previous := range []PRState{PRNone, PRQueued} {
		t.Run("previous="+string(previous), func(t *testing.T) {
			e := newEnv(t)
			s := prWorker(t, e, "w1")
			var asked [][]string
			if previous != PRNone {
				e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": previous}, &asked)
				listed(t, e, false)
			}
			var stopped Observed
			e.deps.PRStates = func(ctx context.Context, branches []string) (map[string][]PullRequest, error) {
				if closed, err := closeWorkerRow(e.deps, s.Run, delegationledger.EndStop); err != nil || !closed {
					t.Fatalf("close %v err %v", closed, err)
				}
				stopped, _ = ReadObserved(e.runFolder(s.Run))
				if stopped.PR != previous || (previous != PRNone && stopped.State != StateEnded) {
					t.Fatalf("stop wrote %+v", stopped)
				}
				return prReader(map[string]PRState{"delegate/w1": PRMerged}, &asked)(ctx, branches)
			}
			listed(t, e, false)
			if got, _ := ReadObserved(e.runFolder(s.Run)); got != stopped {
				t.Fatalf("slow list wrote %+v over %+v", got, stopped)
			}
		})
	}
}

func TestList_IncompleteBranchKeepsObservation(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PRQueued}, &asked)
	listed(t, e, false)
	e.deps.PRStates = func(context.Context, []string) (map[string][]PullRequest, error) {
		return map[string][]PullRequest{"delegate/w1": nil}, nil
	}
	row := listed(t, e, false)["w1"]
	if got := keptPR(e.runFolder(s.Run)); got != PRQueued || row.PR != PRQueued || row.Group != GroupLanding || treeGroup(t, e, s.Run) != GroupLanding {
		t.Fatalf("partial lookup kept %q, want queued, row %+v", got, row)
	}
}

func TestList_OneWorktreeRead(t *testing.T) {
	e, _ := gitEnv(t)
	for _, name := range []string{"first", "second", "third"} {
		s, err := Spawn(context.Background(), e.deps, e.wtOpts(name))
		if err != nil {
			t.Fatal(err)
		}
		e.event(s.Run, "sid-"+name, runstore.KindSessionStart)
		if name == "first" {
			gitIn(t, s.Worktree, "switch", "-q", "-c", "fix/moved")
			alias := filepath.Join(t.TempDir(), "linked checkout")
			if err := os.Symlink(s.Worktree, alias); err != nil {
				t.Fatal(err)
			}
			if _, err := UpdateInfo(e.runFolder(s.Run), func(info *Info) { info.Worktree = alias }); err != nil {
				t.Fatal(err)
			}
		}
	}
	// An unrelated checkout at the old path must not supply a branch.
	other := prWorker(t, e, "other")
	info, err := ReadInfo(e.runFolder(other.Run))
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, info.Worktree, "init", "-q", "-b", "unrelated")
	log := countListGit(t)
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"fix/moved": PRApproved}, &asked)
	rows := listed(t, e, false)
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(calls), "\n") != 1 || !strings.Contains(string(calls), "worktree list --porcelain") {
		t.Errorf("want one git worktree list --porcelain, got:\n%s", calls)
	}
	want := [][]string{{"delegate/other", "delegate/second", "delegate/third", "fix/moved"}}
	if !reflect.DeepEqual(asked, want) || rows["first"].PR != PRApproved {
		t.Errorf("asked %v, want %v, moved PR %q", asked, want, rows["first"].PR)
	}
}

func countListGit(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	t.Setenv("REAL_LIST_GIT", git)
	t.Setenv("LIST_GIT_LOG", log)
	const script = `#!/bin/sh
echo "$@" >> "$LIST_GIT_LOG"
exec "$REAL_LIST_GIT" "$@"
`
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func TestList_PRPreservesNewerReadiness(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	var asked [][]string
	e.deps.PRStates = func(ctx context.Context, branches []string) (map[string][]PullRequest, error) {
		e.event(s.Run, "sid-w1", runstore.KindPrompt)
		e.deps.PRStates = nil
		if row := listed(t, e, false)["w1"]; row.State != StateWorking {
			t.Fatalf("second list: %+v", row)
		}
		return prReader(map[string]PRState{"delegate/w1": PRApproved}, &asked)(ctx, branches)
	}
	listed(t, e, false)
	got, _ := ReadObserved(e.runFolder(s.Run))
	if got.State != StateWorking || got.Group != GroupWorking || got.PR != PRApproved {
		t.Fatalf("want working with approved PR, got %+v", got)
	}
}

func TestList_StopBeforeReadiness(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PRQueued}, &asked)
	listed(t, e, false)
	infoLoaded = func(run string) {
		if run != s.Run {
			return
		}
		infoLoaded = nil
		if closed, err := closeWorkerRow(e.deps, run, delegationledger.EndStop); err != nil || !closed {
			t.Fatalf("close %v err %v", closed, err)
		}
	}
	t.Cleanup(func() { infoLoaded = nil })
	listed(t, e, false)
	got, _ := ReadObserved(e.runFolder(s.Run))
	if got.State != StateEnded || got.PR != PRQueued {
		t.Fatalf("want stopped with queued PR, got %+v", got)
	}
}

func TestList_CleanupDuringPRLookup(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	dir := e.runFolder(s.Run).Dir()
	var asked [][]string
	e.deps.PRStates = func(ctx context.Context, branches []string) (map[string][]PullRequest, error) {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		return prReader(map[string]PRState{"delegate/w1": PRApproved}, &asked)(ctx, branches)
	}
	listed(t, e, false)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("list recreated swept run folder: stat error %v", err)
	}
}

func TestList_NoVisibleWorktreeSkipsGit(t *testing.T) {
	e := newEnv(t)
	old := prWorker(t, e, "old")
	if closed, err := closeWorkerRow(e.deps, old.Run, delegationledger.EndStop); err != nil || !closed {
		t.Fatalf("close %v err %v", closed, err)
	}
	e.spawn("shared")
	log := countListGit(t)
	var asked [][]string
	e.deps.PRStates = prReader(nil, &asked)
	rows := listed(t, e, false)
	if len(rows) != 1 || rows["shared"].Run == "" || len(asked) != 0 {
		t.Fatalf("rows %+v asked %v", rows, asked)
	}
	if calls, err := os.ReadFile(log); !os.IsNotExist(err) {
		t.Fatalf("want no git calls, got %s err %v", calls, err)
	}
}

func TestList_FirstPRAfterStop(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	if row := listed(t, e, false)["w1"]; row.State != StateReady || row.PR != PRNone {
		t.Fatalf("initial row %+v", row)
	}
	if closed, err := closeWorkerRow(e.deps, s.Run, delegationledger.EndStop); err != nil || !closed {
		t.Fatalf("close %v err %v", closed, err)
	}
	var asked [][]string
	e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PRApproved}, &asked)
	row := listed(t, e, true)["w1"]
	got, ok := ReadObserved(e.runFolder(s.Run))
	tree := treeGroup(t, e, s.Run)
	if !ok || got.State != StateEnded || got.PR != PRApproved || got.Group != GroupLanding || tree != GroupLanding || row.Group != GroupLanding {
		t.Fatalf("want ended and landing, saved %+v tree %q list %q", got, tree, row.Group)
	}
}

func TestList_SlowLookupPreservesNewerPR(t *testing.T) {
	e := newEnv(t)
	s := prWorker(t, e, "w1")
	var asked [][]string
	e.deps.PRStates = func(ctx context.Context, branches []string) (map[string][]PullRequest, error) {
		e.deps.PRStates = prReader(map[string]PRState{"delegate/w1": PRMerged}, &asked)
		if row := listed(t, e, false)["w1"]; row.PR != PRMerged {
			t.Fatalf("second list %+v", row)
		}
		return prReader(map[string]PRState{"delegate/w1": PROpen}, &asked)(ctx, branches)
	}
	listed(t, e, false)
	got, _ := ReadObserved(e.runFolder(s.Run))
	if got.PR != PRMerged || got.Group != GroupResolved {
		t.Fatalf("slow list replaced merge with %+v", got)
	}
}
