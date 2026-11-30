package main

// Tests for third-review finding 2 on feat-7e33d2ab: a start of a pending
// in-progress item decides on its lane under the item lock. Two starts that
// interleave both end bound to one lane, or one waits for the other, and an
// opener's rollback never removes a lane the other start then uses.

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/workitem"
)

// pendingInProgressItem makes an in-progress feature whose lane pending
// marker says the next start opens its lane.
func pendingInProgressItem(t *testing.T) (hgDir, trackID, feat string) {
	t.Helper()
	_, hgDir = prepProject(t)
	trackID = testSetupTrack(t, hgDir)
	feat = createItem(t, hgDir, "feature", "Pending Race", trackID)
	markInProgress(t, hgDir, feat)
	if err := lane.NewStore(hgDir).MarkPending(trackID, feat); err != nil {
		t.Fatal(err)
	}
	return hgDir, trackID, feat
}

// openForRace runs one start's lane step on its own project handle, as a
// separate process would.
func openForRace(hgDir, feat string) (*lane.OpenResult, error) {
	p, err := workitem.Open(hgDir, "claude-code")
	if err != nil {
		return nil, err
	}
	defer p.Close()
	res, _, err := openItemLane(hgDir, collectionFor(p, "feature"), "feature", feat, false)
	return res, err
}

type raceOut struct {
	res *lane.OpenResult
	err error
}

// raceTwoStarts holds a second start in the window after it read the item,
// lets an opener open the lane, then releases the second start and ends the
// opener with finish (Commit, or Rollback for a failed status change). It
// returns the opener's result and the second start's result.
func raceTwoStarts(t *testing.T, hgDir, feat string, finish func(*lane.OpenResult)) (*lane.OpenResult, *lane.OpenResult) {
	t.Helper()
	reached, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	old := laneStartWindow
	laneStartWindow = func() {
		first := false
		once.Do(func() { first = true })
		if first {
			close(reached)
			<-release
		}
	}
	t.Cleanup(func() { laneStartWindow = old })

	done := make(chan raceOut, 1)
	go func() {
		res, err := openForRace(hgDir, feat)
		done <- raceOut{res, err}
	}()
	<-reached
	opener, err := openForRace(hgDir, feat)
	if err != nil || opener == nil {
		close(release)
		t.Fatalf("opener: result %v, err %v", opener, err)
	}
	close(release)
	var got *raceOut
	select {
	case o := <-done:
		got = &o
	case <-time.After(500 * time.Millisecond):
	}
	finish(opener)
	if got == nil {
		o := <-done
		got = &o
	}
	if got.err != nil {
		t.Fatalf("second start: %v", got.err)
	}
	if got.res == nil {
		t.Fatal("the second start of a pending in-progress item bound to no lane: it read the entry and the marker outside the item lock")
	}
	got.res.Commit()
	return opener, got.res
}

func TestFeatureStart_ConcurrentPendingStartsShareOneLane(t *testing.T) {
	hgDir, _, feat := pendingInProgressItem(t)
	opener, second := raceTwoStarts(t, hgDir, feat, func(r *lane.OpenResult) { r.Commit() })
	if !samePathCmd(opener.AbsWorktree(), second.AbsWorktree()) {
		t.Errorf("the two starts used different worktrees: %s and %s", opener.AbsWorktree(), second.AbsWorktree())
	}
	if second.Created {
		t.Error("the second start made its own entry instead of re-entering the opener's lane")
	}
}

func TestFeatureStart_OpenerRollbackKeepsWaitingStartsLane(t *testing.T) {
	hgDir, trackID, feat := pendingInProgressItem(t)
	_, second := raceTwoStarts(t, hgDir, feat, func(r *lane.OpenResult) {
		// The opener's status change failed, so it undoes its lane.
		if err := r.Rollback(); err != nil {
			t.Errorf("opener rollback: %v", err)
		}
	})
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil || l.Item(feat) == nil {
		t.Fatalf("the opener's rollback removed the lane the second start uses (err %v)", err)
	}
	if got := l.Item(feat).Branch; got != second.Item.Branch {
		t.Errorf("entry branch = %s, want the second start's %s", got, second.Item.Branch)
	}
	if _, err := os.Stat(second.AbsWorktree()); err != nil {
		t.Errorf("the second start's worktree is gone: %v", err)
	}
}

func samePathCmd(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// Guard for the no-commit path moved under the lock: an in-progress item
// from before lanes, with no marker, gets no marker from a restart.
func TestFeatureStart_NoCommitRestartOfUnmarkedItemWritesNoMarker(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Old No Commit", trackID)
	markInProgress(t, hgDir, feat)
	branch := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD")
	provGit(t, tmpDir, "update-ref", "-d", "refs/heads/"+branch)

	startForLaneTest(t, "feature", feat)
	if pending, _ := lane.NewStore(hgDir).HasPending(trackID, feat); pending {
		t.Error("a restart of an unmarked in-progress item wrote a lane pending marker")
	}
}
