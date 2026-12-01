package main

// Tests for fourth-review finding 2 on feat-7e33d2ab: a managed launcher
// decides on the item's lane under the item lock, and only re-enters an
// entry that exists. It never cuts a lane. It waits for a start that holds
// the lock, then follows what that start left: no entry after a rollback,
// the new lane after a commit.

import (
	"io"
	"sync"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/lane"
)

type launchOut struct {
	path string
	ok   bool
	err  error
}

// launchInBackground runs the launcher's lane lookup for feat in a
// goroutine. hold, when set, runs in the launcher's window before the lock.
func launchInBackground(t *testing.T, feat string, hold func()) <-chan launchOut {
	t.Helper()
	var once sync.Once
	old := laneLaunchWindow
	laneLaunchWindow = func() { once.Do(hold) }
	t.Cleanup(func() { laneLaunchWindow = old })
	done := make(chan launchOut, 1)
	go func() {
		p, ok, err := laneWorktreeForLaunch(io.Discard, feat)
		done <- launchOut{p, ok, err}
	}()
	return done
}

// (a) The launcher sees the entry of a start that holds the lock, waits,
// and the start rolls back: the launcher gets no lane and cuts none.
func TestLaneLaunch_WaitsForStartThatRollsBack(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Launch Rollback", trackID)
	start, err := openForRace(hgDir, feat)
	if err != nil || start == nil {
		t.Fatalf("start: result %v, err %v", start, err)
	}
	reached := make(chan struct{})
	done := launchInBackground(t, feat, func() { close(reached) })
	<-reached
	time.Sleep(150 * time.Millisecond) // let the launcher block on the item lock
	if err := start.Rollback(); err != nil {
		t.Fatalf("start rollback: %v", err)
	}
	got := <-done
	if got.err != nil {
		t.Fatalf("launcher: %v", got.err)
	}
	if got.ok {
		t.Errorf("the launcher cut a lane at %s for a start that rolled back", got.path)
	}
	if l, err := lane.NewStore(hgDir).Read(trackID); err == nil && l.Item(feat) != nil {
		t.Errorf("the record holds an entry for %s on %s after its only start rolled back", feat, l.Item(feat).Branch)
	}
	if b := provGit(t, tmpDir, "branch", "--list", "feature/"+feat); b != "" {
		t.Errorf("branch %q exists after the only start rolled back", b)
	}
}

// (b) The launcher reaches its window before a start opens the lane, the
// start then holds the lock and commits: the launcher waits and gets that
// lane's worktree, not the legacy one.
func TestLaneLaunch_WaitsForStartThatCommits(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Launch Commit", trackID)
	reached, release := make(chan struct{}), make(chan struct{})
	done := launchInBackground(t, feat, func() {
		close(reached)
		<-release
	})
	<-reached
	start, err := openForRace(hgDir, feat)
	if err != nil || start == nil {
		close(release)
		t.Fatalf("start: result %v, err %v", start, err)
	}
	close(release)
	time.Sleep(150 * time.Millisecond) // let the launcher block on the item lock
	start.Commit()
	got := <-done
	if got.err != nil {
		t.Fatalf("launcher: %v", got.err)
	}
	if !got.ok {
		t.Fatal("the launcher used the legacy worktree while a start was opening the item's lane")
	}
	assertLaneWorktree(t, tmpDir, trackID, feat, got.path)
}
