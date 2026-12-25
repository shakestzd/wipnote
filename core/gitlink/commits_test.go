package gitlink_test

import (
	"slices"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
)

func TestCommits_LeavesOutTheDefaultBranch(t *testing.T) {
	repo, owner := project(t)
	name := branch(t, repo)
	mine := commit(t, repo, "b.txt", "b")
	run(t, repo, "checkout", "-q", "main")
	commit(t, repo, "theirs.txt", "x")
	run(t, repo, "checkout", "-q", name)

	t.Run("merged in", func(t *testing.T) {
		run(t, repo, "merge", "-q", "--no-edit", "main")
		own, landed, b := gitlink.Commits(repo, record(t, owner))
		if !slices.Equal(own, []string{mine}) || len(landed) != 0 || b.Landed {
			t.Errorf("own=%v landed=%v, want only %s", own, landed, mine)
		}
	})
	t.Run("rebased onto it", func(t *testing.T) {
		run(t, repo, "reset", "-q", "--hard", mine)
		run(t, repo, "rebase", "-q", "main")
		own, _, _ := gitlink.Commits(repo, record(t, owner))
		if want := run(t, repo, "rev-parse", "HEAD"); !slices.Equal(own, []string{want}) {
			t.Errorf("own=%v, want %s", own, want)
		}
	})
}

// twoCommits is a project whose item branch has two commits while main moved on.
func twoCommits(t *testing.T) (repo, owner, name string) {
	repo, owner = project(t)
	name = branch(t, repo)
	commit(t, repo, "b.txt", "one")
	commit(t, repo, "b.txt", "two")
	run(t, repo, "checkout", "-q", "main")
	commit(t, repo, "theirs.txt", "x")
	return repo, owner, name
}

func TestCommits_FindsWhatLanded(t *testing.T) {
	t.Run("squash merge, branch deleted", func(t *testing.T) {
		repo, owner, name := twoCommits(t)
		_, _, seen := gitlink.Commits(repo, record(t, owner))
		if err := gitlink.Save(owner, record(t, owner), seen); err != nil {
			t.Fatal(err)
		}
		run(t, repo, "merge", "-q", "--squash", name)
		run(t, repo, "commit", "-q", "-m", "Add login page (#7)")
		if _, landed, b := gitlink.Commits(repo, record(t, owner)); len(landed) != 1 || b.Landed {
			t.Errorf("landed=%v Landed=%v, want it open while its branch holds the old commits", landed, b.Landed)
		}
		run(t, repo, "branch", "-D", name)
		run(t, repo, "branch", name+"/oauth") // another branch below the old name
		_, landed, b := gitlink.Commits(repo, record(t, owner))
		if want := run(t, repo, "rev-parse", "HEAD"); !slices.Equal(landed, []string{want}) || !b.Landed {
			t.Errorf("landed=%v, want the squash commit %s", landed, want)
		}
	})
	t.Run("rebase merge", func(t *testing.T) {
		repo, owner, name := twoCommits(t)
		run(t, repo, "cherry-pick", "main.."+name)
		_, landed, _ := gitlink.Commits(repo, record(t, owner))
		if len(landed) != 2 {
			t.Errorf("landed=%v, want both rebased commits", landed)
		}
	})
}

func TestCommits_OpenUntilAllOfItLanded(t *testing.T) {
	t.Run("one commit of two cherry-picked", func(t *testing.T) {
		repo, owner, name := twoCommits(t)
		run(t, repo, "cherry-pick", name+"~1")
		_, landed, b := gitlink.Commits(repo, record(t, owner))
		if len(landed) != 1 || b.Landed {
			t.Errorf("landed=%v Landed=%v, want one commit and an open branch", landed, b.Landed)
		}
	})
	t.Run("true merge", func(t *testing.T) {
		repo, owner, name := twoCommits(t)
		run(t, repo, "merge", "-q", "--no-ff", "--no-edit", name)
		own, landed, b := gitlink.Commits(repo, record(t, owner))
		if len(own) != 2 || len(landed) != 0 || !b.Landed {
			t.Errorf("own=%v landed=%v Landed=%v, want the two commits themselves", own, landed, b.Landed)
		}
	})
	t.Run("only a fork took it", func(t *testing.T) {
		repo, owner, name := twoCommits(t)
		run(t, repo, "remote", "add", "fork", repo)
		run(t, repo, "update-ref", "refs/remotes/fork/main", name)
		if _, _, b := gitlink.Commits(repo, record(t, owner)); b.Landed {
			t.Error("the item settled before the project's own default branch had its work")
		}
	})
	t.Run("not merged", func(t *testing.T) {
		repo, owner, _ := twoCommits(t)
		if _, landed, b := gitlink.Commits(repo, record(t, owner)); len(landed) != 0 || b.Landed {
			t.Errorf("landed=%v Landed=%v, want nothing", landed, b.Landed)
		}
	})
}
