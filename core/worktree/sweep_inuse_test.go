package worktree

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The store can know the item of a branch whose name holds no id.
func TestSweep_KeepsBranchTheStoreLinksToAnUnfinishedItem(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "readable-name")
	mergedBranch(t, repo, "other")
	guards := Guards{
		ItemStatus: func(id string) string { return map[string]string{"feat-aaaaaaa1": "in-progress"}[id] },
		BranchItems: func(branch string) []string {
			return map[string][]string{"readable-name": {"feat-aaaaaaa1"}}[branch]
		},
		WorkerHolding: func(string) string { return "somebody" },
	}

	sweep(t, repo, true, guards)

	if !keptBranch(t, repo, "readable-name") || keptBranch(t, repo, "other") {
		t.Errorf("want only the linked branch kept:\n%s", refs(t, repo))
	}
}

// A pull request can be opened while the sweep is deleting other branches.
func TestSweep_KeepsBranchWhosePullRequestOpensDuringTheSweep(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "a-first")
	mergedBranch(t, repo, "b-second")
	ghOpenPRs = func(string) (map[string]int, error) {
		if keptBranch(t, repo, "a-first") {
			return nil, nil
		}
		return map[string]int{"b-second": 7}, nil
	}

	sweep(t, repo, true, Guards{})

	if keptBranch(t, repo, "a-first") || !keptBranch(t, repo, "b-second") {
		t.Errorf("want only b-second kept:\n%s", refs(t, repo))
	}
}

// A rebase or a bisect detaches HEAD, so no worktree lists the branch it needs.
func TestSweep_KeepsBranchInTheMiddleOfARebaseOrBisect(t *testing.T) {
	help, _ := exec.Command("git", "rebase", "-h").CombinedOutput()
	for name, c := range map[string]struct {
		branch string
		args   []string
	}{
		"rebase, merge backend": {"topic", []string{"rebase", "--merge", "--onto", "onto", "base"}},
		"rebase, apply backend": {"topic", []string{"rebase", "--apply", "--onto", "onto", "base"}},
		"rebase that moves a lower branch": {"lower",
			[]string{"rebase", "--update-refs", "--onto", "onto", "base"}},
		"bisect": {"topic", []string{"bisect", "start", "topic", "base"}},
	} {
		t.Run(name, func(t *testing.T) {
			if c.args[1] == "--update-refs" && !strings.Contains(string(help), "update-refs") {
				t.Skip("git rebase has no --update-refs")
			}
			repo := sweepRepo(t)
			gitRun(t, repo, "tag", "base")
			branchWith(t, repo, "onto", "t1.txt")
			gitRun(t, repo, "checkout", "-q", "onto")
			commitText(t, repo, "t1.txt", "conflicts\n")
			branchWith(t, repo, "topic", "t1.txt", "t2.txt", "t3.txt")
			gitRun(t, repo, "branch", "lower", "topic~1")
			gitRun(t, repo, "merge", "-q", "--no-ff", "-m", "merge", "topic")
			wt := filepath.Join(repo, ".claude", "worktrees", "busy")
			gitRun(t, repo, "worktree", "add", "-q", wt, "topic")
			args := append([]string{"-C", wt, "-c", "user.name=t", "-c", "user.email=t@t"}, c.args...)
			out, _ := exec.Command("git", args...).CombinedOutput() // a conflict is an error
			if head := gitRun(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); head != "HEAD" {
				t.Fatalf("HEAD is on %s, want detached:\n%s", head, out)
			}

			dry := sweep(t, repo, false, Guards{})[c.branch]
			if dry.Delete || dry.Reason == "" {
				t.Errorf("listed for deletion: %+v", dry)
			}
			sweep(t, repo, true, Guards{})
			if !keptBranch(t, repo, c.branch) {
				t.Errorf("%s was deleted", c.branch)
			}
			if why := deleteBranch(repo, c.branch, gitRun(t, repo, "rev-parse", c.branch)); why == "" {
				t.Errorf("deleteBranch deleted %s", c.branch)
			}
		})
	}
}
