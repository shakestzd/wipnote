package worktree

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func storeOf(repo string) string { return filepath.Join(repo, ".wipnote") }

// stubPR stands in for the pull request lookup.
func stubPR(t *testing.T, lookup prLookup) {
	t.Helper()
	old := ghMergedPR
	ghMergedPR = lookup
	t.Cleanup(func() { ghMergedPR = old })
}

func put(t *testing.T, path string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The same change landed on main as another commit: the trees match, the
// commits are still only on the branch.
func TestRemoveIfClean_TreeMatchAloneKeepsTheBranch(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	tip := commitWork(t, p, "b.txt", "b")
	commitWork(t, repo, "b.txt", "b")
	gitRun(t, repo, "commit", "-q", "--amend", "-m", "squashed")
	if gitRun(t, repo, "rev-parse", "HEAD^{tree}") != gitRun(t, repo, "rev-parse", "delegate/w^{tree}") {
		t.Fatal("setup: the trees should match")
	}
	noGH(t)
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if !r.BranchKept || r.Tip != tip || !hasBranch(repo, "delegate/w") {
		t.Fatalf("%+v", r)
	}
}

func TestRemoveIfClean_MergedPullRequestDeletesTheBranch(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	tip := commitWork(t, p, "b.txt", "b")
	var asked string
	stubPR(t, func(_, branch, sha string) (int, bool, error) {
		asked = branch + " " + sha
		return 7, true, nil
	})
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if r.Kept || r.BranchKept || r.Merged != "merged (PR #7)" || asked != "delegate/w "+tip || hasBranch(repo, "delegate/w") {
		t.Fatalf("%+v asked %q", r, asked)
	}
}

func TestRemoveIfClean_FailedCheckKeepsBoth(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	commitWork(t, p, "b.txt", "b")
	stubPR(t, func(string, string, string) (int, bool, error) {
		return 0, false, errors.New("gh is offline")
	})
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if !r.Kept || !r.BranchKept || !strings.Contains(r.Why, "gh is offline") || !exists(p) {
		t.Fatalf("%+v", r)
	}
}

func TestRemoveIfClean_StatErrorIsNotAMissingFolder(t *testing.T) {
	repo := newRepo(t)
	gitRun(t, repo, "branch", "delegate/w")
	under := filepath.Join(repo, "a.txt", "w") // stat fails: a.txt is a file
	r := RemoveIfClean(repo, under, "delegate/w", gitRun(t, repo, "rev-parse", "HEAD"), storeOf(repo), nil)
	if !r.Kept || !r.BranchKept || !hasBranch(repo, "delegate/w") {
		t.Fatalf("%+v", r)
	}
}

// ignoredEnv makes a worktree holding an ignored .env.
func ignoredEnv(t *testing.T) (repo, path, base string) {
	t.Helper()
	noGH(t)
	repo = newRepo(t)
	commitWork(t, repo, ".gitignore", ".env\n")
	path, base = delegateWT(t, repo, "w")
	put(t, filepath.Join(path, "conf", ".env"))
	return repo, path, base
}

func TestRemoveIfClean_ArchivesIgnoredFilesThenRemoves(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if r.Kept || exists(p) || !strings.HasPrefix(r.Archive, filepath.Join(storeOf(repo), "archive", "worktrees")) {
		t.Fatalf("%+v", r)
	}
	if got := tarBodies(t, r.Archive)["conf/.env"]; got != "x" {
		t.Fatalf("archived %q", got)
	}
}

func TestRemoveIfClean_FailedArchiveKeepsTheWorktree(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	r := RemoveIfClean(repo, p, "delegate/w", base, filepath.Join(repo, "a.txt"), nil) // a file, not a store
	if !r.Kept || !r.BranchKept || r.Archive != "" || !strings.Contains(r.Why, "archive") || !exists(filepath.Join(p, "conf", ".env")) {
		t.Fatalf("%+v", r)
	}
}

func TestRemoveIfClean_IgnoredFileWrittenAfterTheArchiveKeepsTheWorktree(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	beforeRemoval = func() { put(t, filepath.Join(p, ".env")) }
	t.Cleanup(func() { beforeRemoval = func() {} })
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if !r.Kept || r.Archive != "" || !strings.Contains(r.Why, "changed") || !exists(p) {
		t.Fatalf("%+v", r)
	}
	if left, _ := filepath.Glob(filepath.Join(storeOf(repo), "archive", "worktrees", "*.tar.gz")); len(left) != 0 {
		t.Fatalf("spare archive left: %v", left)
	}
}

// The clean guard's rule: commits on a remote-tracking ref are not lost.
func TestRemoveIfClean_PushedBranchIsDeleted(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	tip := commitWork(t, p, "b.txt", "b")
	gitRun(t, repo, "update-ref", "refs/remotes/origin/delegate/w", tip)
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if r.Kept || r.BranchKept || r.Tip != tip || hasBranch(repo, "delegate/w") {
		t.Fatalf("%+v", r)
	}
}

func TestRemoveIfClean_OperationInProgressKeepsTheWorktree(t *testing.T) {
	for _, mark := range []string{"rebase-merge/head-name", "rebase-apply/next", "MERGE_HEAD", "CHERRY_PICK_HEAD", "BISECT_LOG"} {
		t.Run(mark, func(t *testing.T) {
			repo := newRepo(t)
			p, base := delegateWT(t, repo, "w")
			dir := gitRun(t, p, "rev-parse", "--absolute-git-dir")
			put(t, filepath.Join(dir, mark))
			if mark == "MERGE_HEAD" || mark == "CHERRY_PICK_HEAD" {
				_ = os.WriteFile(filepath.Join(dir, mark), []byte(base+"\n"), 0o644)
			}
			r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
			if !r.Kept || !strings.Contains(r.Why, "in progress") || !exists(p) {
				t.Fatalf("%+v", r)
			}
		})
	}
}

// The record is written before the delete: a failed write keeps the branch,
// and the checkout list is read after it.
func TestRemoveIfClean_RecordsTheTipBeforeDeleting(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	var seen Removal
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), func(rec Removal) error {
		seen = rec
		if !hasBranch(repo, "delegate/w") {
			t.Error("recorded after the delete")
		}
		return errors.New("disk full")
	})
	if seen.Tip != base || !seen.Deleted || !r.BranchKept || !strings.Contains(r.Why, "disk full") || !hasBranch(repo, "delegate/w") {
		t.Fatalf("seen %+v result %+v", seen, r)
	}
}

func TestRemoveIfClean_CheckoutMadeBeforeTheDeleteKeepsTheBranch(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	other := filepath.Join(t.TempDir(), "other")
	var last Removal
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), func(r Removal) error {
		if last = r; r.Deleted {
			gitRun(t, repo, "worktree", "add", "-q", "--force", other, "delegate/w")
		}
		return nil
	})
	if !r.BranchKept || !strings.Contains(r.Why, "checked out") || !hasBranch(repo, "delegate/w") {
		t.Fatalf("%+v", r)
	}
	if last.Deleted {
		t.Error("the last note still says that the branch is deleted")
	}
}

func TestRemoveIfClean_RecordAndArchiveFailuresAreBothSaid(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	r := RemoveIfClean(repo, p, "delegate/w", base, filepath.Join(repo, "a.txt"), // a file, not a store
		func(Removal) error { return errors.New("disk full") })
	if !r.Kept || !r.BranchKept || !strings.Contains(r.Why, "disk full") || !strings.Contains(r.Why, "cannot archive") {
		t.Fatalf("%+v", r)
	}
}

// A switch to another branch at the same commit makes this someone's checkout.
func TestRemoveIfClean_KeepsAWorktreeOnAnotherBranch(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	gitRun(t, p, "checkout", "-q", "-b", "other")
	if r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil); !r.Kept || !strings.Contains(r.Why, "other") || !exists(p) {
		t.Fatalf("%+v", r)
	}
}

func TestRemoveIfClean_CommitMadeDuringTheArchiveKeepsTheWorktree(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	beforeRemoval = func() {
		gitRun(t, p, "checkout", "-q", "--detach")
		commitWork(t, p, "late.txt", "l")
	}
	t.Cleanup(func() { beforeRemoval = func() {} })
	if r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil); !r.Kept || r.Archive != "" || !exists(p) {
		t.Fatalf("%+v", r)
	}
}

// Git status hides these edits, and a commit past the base no longer keeps the
// checkout, so the edit itself must.
func TestRemoveIfClean_HiddenEditKeepsAWorktreeWithCommits(t *testing.T) {
	noGH(t)
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		repo := newRepo(t)
		p, base := delegateWT(t, repo, "w")
		commitWork(t, p, "b.txt", "b")
		hideEdit(t, p, flag, rewrite)
		r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
		if !r.Kept || !strings.Contains(r.Why, "hidden") {
			t.Errorf("%s: %+v", flag, r)
		}
		if got, err := os.ReadFile(filepath.Join(p, "a.txt")); err != nil || string(got) != "b\n" {
			t.Errorf("%s: the edit is lost: %q, %v", flag, got, err)
		}
	}
}

// A squash-merged branch often stays on the remote. It is merged all the same.
func TestRemoveIfClean_MergedPullRequestWinsOverPushed(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	tip := commitWork(t, p, "b.txt", "b")
	gitRun(t, repo, "update-ref", "refs/remotes/origin/delegate/w", tip)
	stubPR(t, func(string, string, string) (int, bool, error) { return 7, true, nil })
	r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	if !r.Deleted || r.Merged == BranchPushed || !strings.Contains(r.Merged, "#7") {
		t.Fatalf("%+v", r)
	}
}

// The remote holds the commits, so a failed lookup puts nothing at risk.
func TestRemoveIfClean_PushedBranchNeedsNoPullRequestLookup(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	tip := commitWork(t, p, "b.txt", "b")
	gitRun(t, repo, "update-ref", "refs/remotes/origin/delegate/w", tip)
	stubPR(t, func(string, string, string) (int, bool, error) { return 0, false, errors.New("gh is offline") })
	if r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil); !r.Deleted || r.Merged != BranchPushed {
		t.Fatalf("%+v", r)
	}
}

func TestRemoveIfClean_KeepsAFolderThatAProgramWorksIn(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	workIn(t, p)
	if r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil); !r.Kept || !r.BranchKept || !strings.Contains(r.Why, "a program still has it") {
		t.Fatalf("%+v", r)
	}
	if !exists(p) {
		t.Error("the folder is not back in its place")
	}
}

// A resume that fails removes only what it made, not a branch it found.
func TestRemoveKeepingBranch_KeepsAPushedBranch(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	commitWork(t, p, "a.txt", "work\n")
	tip, _ := git(p, "rev-parse", "HEAD")
	git(repo, "update-ref", "refs/remotes/origin/delegate/w", tip)
	var noted Removal
	r := RemoveKeepingBranch(repo, p, "delegate/w", base, storeOf(repo), func(r Removal) error { noted = r; return nil })
	if r.Kept || !r.BranchKept || r.Deleted || noted.Deleted {
		t.Fatalf("removal %+v, noted %+v", r, noted)
	}
	if got, _ := BranchTip(repo, "delegate/w"); got != tip {
		t.Fatalf("branch at %q, want %s", got, tip)
	}
}

// A worktree on a drive that is not mounted looks missing too. Its record holds
// its index and HEAD, so only the removed worktree's record goes.
func TestMissingFoldersOfOtherWorktreesKeepTheirRecords(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	other := filepath.Join(t.TempDir(), "drive")
	if out, err := git(repo, "worktree", "add", "-q", "-b", "other", other); err != nil {
		t.Fatal(out)
	}
	for _, dir := range []string{other, p} {
		if err := os.Rename(dir, dir+"-away"); err != nil {
			t.Fatal(err)
		}
	}
	RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil)
	list, _ := git(repo, "worktree", "list", "--porcelain")
	if !strings.Contains(list, "refs/heads/other") || strings.Contains(list, "delegate/w") {
		t.Errorf("after the removal:\n%s", list)
	}
	git(repo, "branch", "-f", "delegate/w", base)
	if err := AddOnBranch(repo, p, "delegate/w", io.Discard); err != nil {
		t.Fatal(err)
	}
	if list, _ = git(repo, "worktree", "list", "--porcelain"); !strings.Contains(list, "refs/heads/other") {
		t.Errorf("after adding one:\n%s", list)
	}
}

func TestRemoveIfClean_MergeDuringTheLookupCountsAsMerged(t *testing.T) {
	repo := newRepo(t)
	p, base := delegateWT(t, repo, "w")
	commitWork(t, p, "a.txt", "work\n")
	tip, _ := git(p, "rev-parse", "HEAD")
	git(repo, "update-ref", "refs/remotes/origin/delegate/w", tip)
	def := DefaultRef(repo)
	stubPR(t, func(string, string, string) (int, bool, error) {
		git(repo, "update-ref", "refs/heads/"+def, tip)
		return 0, false, nil
	})
	if r := RemoveIfClean(repo, p, "delegate/w", base, storeOf(repo), nil); !r.Deleted || !strings.HasPrefix(r.Merged, MergedAncestor) {
		t.Fatalf("removal %+v", r)
	}
}

// A resume refuses a run whose branch is noted as deleted.
func TestRemoveIfClean_AFolderThatStaysNotesThatTheBranchStays(t *testing.T) {
	repo, p, base := ignoredEnv(t)
	var notes []bool
	r := RemoveIfClean(repo, p, "delegate/w", base, filepath.Join(repo, "a.txt"), func(r Removal) error {
		notes = append(notes, r.Deleted)
		return nil
	})
	if !r.Kept || !hasBranch(repo, "delegate/w") || len(notes) == 0 || notes[len(notes)-1] {
		t.Fatalf("%+v, deleted notes %v", r, notes)
	}
}
