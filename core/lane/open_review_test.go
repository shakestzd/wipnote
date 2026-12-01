package lane_test

// Tests for the review findings on feat-7e33d2ab: lane open must check what
// it finds on disk and in git, and its rollback must touch only what this
// call made.

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func noRecord(t *testing.T, store, laneID string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(store, "lanes", laneID+".html")); !os.IsNotExist(err) {
		t.Errorf("lane record for %s exists (stat err %v), want none", laneID, err)
	}
}

// Finding 2: a plain directory or a file at the worktree path is not a git
// worktree on the item's branch, so the start must fail.
func TestLaneOpen_RefusesNonWorktreeAtPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, p string)
	}{
		{"plain dir", func(t *testing.T, p string) {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"file", func(t *testing.T, p string) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newRepo(t)
			store := filepath.Join(t.TempDir(), ".wipnote")
			const laneID, item = "trk-a1a1a1a1", "feat-a2a2a2a2"
			tc.make(t, filepath.Join(repo, filepath.FromSlash(lane.WorktreeRel(laneID, item))))

			if _, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard); err == nil {
				t.Fatal("want an error when the worktree path is not a git worktree on the item branch")
			}
			noRecord(t, store, laneID)
		})
	}
}

// Finding 2: a registered worktree at the path that holds another branch is
// not the item's worktree either.
func TestLaneOpen_RefusesWorktreeOnOtherBranch(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-a3a3a3a3", "feat-a4a4a4a4"
	p := filepath.Join(repo, filepath.FromSlash(lane.WorktreeRel(laneID, item)))
	git(t, repo, "worktree", "add", "-q", "-b", "other", p, "main")

	if _, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard); err == nil {
		t.Fatal("want an error when the worktree at the path is on another branch")
	}
	noRecord(t, store, laneID)
}

// Finding 3: a <kind>/<item-id> branch that exists before the item has a lane
// entry may hold anything; the first start must refuse it and leave it alone.
func TestLaneOpen_RefusesPreexistingItemBranch(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b1b1b1b1", "feat-b2b2b2b2"
	git(t, repo, "branch", "feature/"+item, "main")
	git(t, repo, "checkout", "-q", "feature/"+item)
	stray := commitFile(t, repo, "stray.txt", "another item's work")
	git(t, repo, "checkout", "-q", "main")

	_, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err == nil {
		t.Fatal("want an error when the item branch already exists with no lane entry")
	}
	if !strings.Contains(err.Error(), "feature/"+item) {
		t.Errorf("error does not name the branch: %v", err)
	}
	if tip := tipOf(t, repo, "feature/"+item); tip != stray {
		t.Errorf("refused start moved the branch: tip %s, want %s", tip, stray)
	}
	noRecord(t, store, laneID)
}

// Finding 3: a branch the lane record already binds to the item is attached
// again when its worktree is gone.
func TestLaneOpen_ReattachesBranchTheRecordBinds(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b3b3b3b3", "feat-b4b4b4b4"
	first := open(t, openReq(repo, store, laneID, item, "feature"))
	abs := filepath.Join(repo, filepath.FromSlash(first.Item.Worktree))
	git(t, repo, "worktree", "remove", abs)

	again := open(t, openReq(repo, store, laneID, item, "feature"))
	if again.Item.Branch != first.Item.Branch {
		t.Errorf("re-entry branch = %q, want %q", again.Item.Branch, first.Item.Branch)
	}
	if got := git(t, abs, "rev-parse", "--abbrev-ref", "HEAD"); got != first.Item.Branch {
		t.Errorf("restored worktree is on %q, want %q", got, first.Item.Branch)
	}
}

// Finding 4: rolling back the first item's start must keep the entry a
// second item added to the same lane in the meantime.
func TestLaneOpen_RollbackKeepsOtherItemsEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID = "trk-c1c1c1c1"
	first := open(t, openReq(repo, store, laneID, "feat-c2c2c2c2", "feature"))
	open(t, openReq(repo, store, laneID, "bug-c3c3c3c3", "bug"))

	if err := first.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil {
		t.Fatalf("rollback removed the lane record that still holds bug-c3c3c3c3: %v", err)
	}
	if l.Item("bug-c3c3c3c3") == nil {
		t.Error("rollback dropped the other item's entry")
	}
	if l.Item("feat-c2c2c2c2") != nil {
		t.Error("rollback kept its own entry")
	}
}

// Finding 5: when another process creates the item branch after this call
// looked, and this call's cut then fails, this call must not delete it.
func TestLaneOpen_FailedCutKeepsBranchAnotherProcessMade(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-d1d1d1d1", "feat-d2d2d2d2"
	side := moveHeadAway(t, repo, "side")
	git(t, repo, "checkout", "-q", "main")
	// A plain file where the lanes folder must go makes the cut fail.
	if err := os.MkdirAll(filepath.Join(repo, ".claude", "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".claude", "worktrees", "lanes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	restore := lane.SetBeforeCutForTest(func() {
		git(t, repo, "branch", "feature/"+item, side)
	})
	defer restore()

	if _, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard); err == nil {
		t.Fatal("want an error when the cut fails")
	}
	if got := git(t, repo, "branch", "--list", "feature/"+item); got == "" {
		t.Fatal("the failed start deleted a branch another process created")
	}
	if tip := tipOf(t, repo, "feature/"+item); tip != side {
		t.Errorf("other process's branch tip = %s, want %s", tip, side)
	}
}

// Finding 6: when the record write fails before the entry is filled in
// (here another process leaves an unreadable record after this call looked),
// the rollback removes the new branch as well as the worktree.
func TestLaneOpen_RecordFailureRemovesNewBranch(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-e1e1e1e1", "feat-e2e2e2e2"
	restore := lane.SetBeforeCutForTest(func() {
		rec := lane.NewStore(store).Path(laneID)
		if err := os.MkdirAll(filepath.Dir(rec), 0o755); err != nil {
			t.Fatal(err)
		}
		bad := `<table data-lane-ledger="true"><tbody><tr data-item-id="feat-zz" data-pull-request="x"></tr></tbody></table>`
		if err := os.WriteFile(rec, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	defer restore()

	if _, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard); err == nil {
		t.Fatal("want an error when the lane record cannot be written")
	}
	if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(lane.WorktreeRel(laneID, item)))); !os.IsNotExist(err) {
		t.Errorf("record failure left the worktree (stat err %v)", err)
	}
	if got := git(t, repo, "branch", "--list", "feature/"+item); got != "" {
		t.Errorf("record failure left branch %q", got)
	}
}

// Finding 8: a repo with an origin remote but no remote-tracking refs must
// not cut from local main; the start fails and tells the user to fetch.
func TestLaneOpen_RemoteWithoutTrackingRefsFails(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f1f1f1f1", "feat-f2f2f2f2"
	git(t, repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "absent.git"))

	_, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err == nil {
		t.Fatal("want an error when origin has no remote-tracking refs")
	}
	if !strings.Contains(err.Error(), "git fetch") {
		t.Errorf("error does not tell the user to fetch: %v", err)
	}
	if got := git(t, repo, "branch", "--list", "feature/"+item); got != "" {
		t.Errorf("failed start left branch %q", got)
	}
	noRecord(t, store, laneID)
}
