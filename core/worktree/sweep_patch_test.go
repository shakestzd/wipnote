package worktree

import (
	"os/exec"
	"strings"
	"testing"
)

// needVerbatim skips a test that needs a patch match: git before 2.39 cannot
// compare patches with their whitespace, so there every such branch is kept.
func needVerbatim(t *testing.T) {
	t.Helper()
	if err := exec.Command("git", "patch-id", "--verbatim").Run(); err != nil {
		t.Skip("git patch-id has no --verbatim")
	}
}

// Main holds the apply and the revert, so the branch's second apply is missing.
func TestSweep_KeepsBranchThatAppliesAgainAfterARevert(t *testing.T) {
	repo := sweepRepo(t)
	apply := branchWith(t, repo, "topic", "t.txt")
	gitRun(t, repo, "checkout", "-q", "topic")
	gitRun(t, repo, "revert", "--no-edit", apply)
	revert := gitRun(t, repo, "rev-parse", "HEAD")
	gitRun(t, repo, "revert", "--no-edit", revert)
	gitRun(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "first.txt")
	gitRun(t, repo, "cherry-pick", apply, revert)

	wantKeptUnmerged(t, repo, "topic")
}

// Two commits can have one patch id. Main must hold the patch twice too.
func TestSweep_CountsEqualPatches(t *testing.T) {
	needVerbatim(t)
	repo := sweepRepo(t)
	lines := func(n int) string { return strings.Repeat("x\n", n) }
	commitText(t, repo, "x.txt", lines(8))
	gitRun(t, repo, "checkout", "-q", "-b", "topic")
	commitText(t, repo, "x.txt", lines(9))
	commitText(t, repo, "x.txt", lines(10))
	gitRun(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "first.txt")
	gitRun(t, repo, "cherry-pick", "topic~1")

	wantKeptUnmerged(t, repo, "topic")

	gitRun(t, repo, "cherry-pick", "topic")
	commitText(t, repo, "x.txt", "later\n") // so the trees cannot show the merge
	if got := sweep(t, repo, false, Guards{})["topic"]; got.Merged != MergedPatch {
		t.Errorf("main holds both patches: %+v", got)
	}
}

// A change that main took and then reverted is not in main, whether main took
// and reverted it in one commit or in several.
func TestSweep_KeepsBranchThatMainReverted(t *testing.T) {
	pick := func(t *testing.T, repo string) { gitRun(t, repo, "cherry-pick", "topic~1", "topic") }
	squash := func(t *testing.T, repo string) { squashInto(t, repo, "topic") }
	for name, c := range map[string]struct {
		take   func(*testing.T, string)
		revert func(t *testing.T, repo string)
	}{
		"picked, one reverted": {pick, func(t *testing.T, repo string) {
			gitRun(t, repo, "revert", "--no-edit", "HEAD~1")
		}},
		"picked, all reverted in one commit": {pick, func(t *testing.T, repo string) {
			gitRun(t, repo, "revert", "--no-commit", "HEAD~2..HEAD")
			gitRun(t, repo, "commit", "-q", "-m", "undo")
		}},
		"squashed, reverted": {squash, func(t *testing.T, repo string) {
			gitRun(t, repo, "revert", "--no-edit", "HEAD")
		}},
		"squashed, one part reverted by hand": {squash, func(t *testing.T, repo string) {
			gitRun(t, repo, "rm", "-q", "p1.txt")
			commitText(t, repo, "a.txt", "changed with it\n")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := sweepRepo(t)
			branchWith(t, repo, "topic", "p1.txt", "p2.txt")
			commitFile(t, repo, "first.txt")
			c.take(t, repo)
			c.revert(t, repo)
			wantKeptUnmerged(t, repo, "topic")
		})
	}
}

// The revert is found by its patch when a later edit hides it from the trees.
func TestSweep_FindsRevertInAFileMainEditedLater(t *testing.T) {
	repo := sweepRepo(t)
	base := strings.Repeat("a\n", 5) + "old\n" + strings.Repeat("b\n", 20) + "end\n"
	commitText(t, repo, "f.txt", base)
	gitRun(t, repo, "checkout", "-q", "-b", "topic")
	commitText(t, repo, "f.txt", strings.Replace(base, "old", "new", 1))
	gitRun(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "first.txt")
	gitRun(t, repo, "cherry-pick", "topic")
	gitRun(t, repo, "revert", "--no-edit", "HEAD")
	commitText(t, repo, "f.txt", strings.Replace(base, "end", "other", 1))

	wantKeptUnmerged(t, repo, "topic")
}
