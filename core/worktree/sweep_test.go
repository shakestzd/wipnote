package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// branchWith makes a local branch with one commit per file and no worktree.
func branchWith(t *testing.T, repo, branch string, files ...string) string {
	t.Helper()
	gitRun(t, repo, "checkout", "-q", "-b", branch, "main")
	for _, f := range files {
		commitFile(t, repo, f)
	}
	gitRun(t, repo, "checkout", "-q", "main")
	return gitRun(t, repo, "rev-parse", branch)
}

func openPRs(t *testing.T, prs map[string]int, err error) {
	t.Helper()
	old := ghOpenPRs
	ghOpenPRs = func(string) (map[string]int, error) { return prs, err }
	t.Cleanup(func() { ghOpenPRs = old })
}

func sweepRepo(t *testing.T) string {
	t.Helper()
	noGH(t)
	openPRs(t, nil, nil)
	return newRepo(t)
}

func sweep(t *testing.T, repo string, apply bool, g Guards) map[string]SweptBranch {
	t.Helper()
	swept, err := SweepBranches(repo, apply, fixed(g))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]SweptBranch{}
	for _, b := range swept {
		byName[b.Name] = b
	}
	return byName
}

func refs(t *testing.T, repo string) string {
	t.Helper()
	return gitRun(t, repo, "for-each-ref", "--format=%(refname) %(objectname)")
}

func keptBranch(t *testing.T, repo, branch string) bool {
	t.Helper()
	return gitRun(t, repo, "for-each-ref", "refs/heads/"+branch) != ""
}

// mergedBranch is merged into main by ancestry, with main moved past it.
func mergedBranch(t *testing.T, repo, branch string) string {
	t.Helper()
	tip := branchWith(t, repo, branch, filepath.Base(branch)+".txt")
	gitRun(t, repo, "merge", "-q", "--no-ff", "-m", "merge "+branch, branch)
	return tip
}

func TestSweep_DryRunChangesNoRef(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "done")
	branchWith(t, repo, "squashed", "s.txt")
	squashInto(t, repo, "squashed")
	before := refs(t, repo)

	got := sweep(t, repo, false, Guards{})

	for _, name := range []string{"done", "squashed"} {
		if !got[name].Delete {
			t.Errorf("%s should be listed for deletion: %+v", name, got[name])
		}
	}
	if after := refs(t, repo); after != before {
		t.Errorf("dry run changed refs:\n%s\nwant:\n%s", after, before)
	}
}

func TestSweep_DeletesMergedBranch(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "done")
	branchWith(t, repo, "open-work", "w.txt")

	got := sweep(t, repo, true, Guards{})

	if keptBranch(t, repo, "done") {
		t.Errorf("merged branch remains: %+v", got["done"])
	}
	if !keptBranch(t, repo, "open-work") || got["open-work"].Reason != "not merged" {
		t.Errorf("unmerged branch: %+v", got["open-work"])
	}
	if got["main"].Delete || got["main"].Reason != "default branch" || !keptBranch(t, repo, "main") {
		t.Errorf("main: %+v", got["main"])
	}
}

func TestSweep_ArchivesUnpushedTipBeforeDelete(t *testing.T) {
	repo := sweepRepo(t)
	tip := branchWith(t, repo, "feature/squashed", "s.txt")
	squashInto(t, repo, "feature/squashed")
	want := "refs/wipnote-archive/feature/squashed/" + tip

	got := sweep(t, repo, true, Guards{})["feature/squashed"]

	if keptBranch(t, repo, "feature/squashed") {
		t.Fatalf("branch remains: %+v", got)
	}
	if got.Archive != want {
		t.Errorf("archive = %q, want %q", got.Archive, want)
	}
	if sha := gitRun(t, repo, "rev-parse", want); sha != tip {
		t.Errorf("archive ref points at %s, want %s", sha, tip)
	}
}

func TestSweep_KeepsBranchWhenArchiveFails(t *testing.T) {
	repo := sweepRepo(t)
	branchWith(t, repo, "squashed", "s.txt")
	squashInto(t, repo, "squashed")
	// A file where the ref folder goes makes update-ref fail.
	if err := os.WriteFile(filepath.Join(repo, ".git", "refs", "wipnote-archive"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got := sweep(t, repo, true, Guards{})["squashed"]

	if !keptBranch(t, repo, "squashed") || got.Delete || !strings.HasPrefix(got.Reason, "cannot archive the tip") {
		t.Errorf("branch must stay: %+v", got)
	}
}

func TestSweep_KeepsWithReason(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "pr-branch")
	mergedBranch(t, repo, "checked-out")
	mergedBranch(t, repo, "feature/feat-aaaaaaa1")
	wt := filepath.Join(repo, ".claude", "worktrees", "co")
	gitRun(t, repo, "worktree", "add", "-q", wt, "checked-out")
	gitRun(t, repo, "branch", "fresh")
	openPRs(t, map[string]int{"pr-branch": 7}, nil)
	guards := Guards{
		ItemStatus: func(id string) string {
			return map[string]string{"feat-aaaaaaa1": "in-progress"}[id]
		},
		// A branch with no worktree has no folder a worker could hold.
		WorkerHolding: func(string) string { return "somebody" },
	}

	got := sweep(t, repo, true, guards)

	for name, want := range map[string]string{
		"pr-branch":             "open pull request #7",
		"checked-out":           "checked out in ",
		"feature/feat-aaaaaaa1": "feat-aaaaaaa1 is in progress",
		"fresh":                 "no commits yet",
	} {
		b := got[name]
		if b.Delete || !strings.HasPrefix(b.Reason, want) || !keptBranch(t, repo, name) {
			t.Errorf("%s: want kept with %q, got %+v", name, want, b)
		}
	}
}

func TestSweep_KeepsWhenPullRequestsUnknown(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "done")
	openPRs(t, nil, errors.New("offline"))

	got := sweep(t, repo, true, Guards{})["done"]

	if !keptBranch(t, repo, "done") || got.Reason != "cannot check for an open pull request: offline" {
		t.Errorf("got %+v", got)
	}
}

// Work that starts after the list was made must still be kept.
func TestSweep_RereadsGuardsBeforeDeleting(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "feature/feat-aaaaaaa1")
	calls := 0
	load := func() (Guards, error) {
		calls++
		if calls == 1 {
			return Guards{}, nil
		}
		return Guards{ItemStatus: func(string) string { return "in-progress" }}, nil
	}

	if _, err := SweepBranches(repo, true, load); err != nil {
		t.Fatal(err)
	}
	if !keptBranch(t, repo, "feature/feat-aaaaaaa1") {
		t.Error("branch deleted although its item had started")
	}
}

// Main changes the same file after the squash, so the trees no longer match
// and only the patch can show the branch was merged.
func TestSweep_FindsSquashMergeByPatch(t *testing.T) {
	needVerbatim(t)
	repo := sweepRepo(t)
	branchWith(t, repo, "squashed", "s1.txt", "s2.txt")
	squashInto(t, repo, "squashed")
	rebased := branchWith(t, repo, "picked", "p1.txt", "p2.txt")
	commitFile(t, repo, "first.txt") // or the picks would recreate the same commits
	gitRun(t, repo, "cherry-pick", rebased+"~1", rebased)
	for _, f := range []string{"s1.txt", "p1.txt"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte("later\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, repo, "commit", "-q", "-am", "later edit")

	got := sweep(t, repo, true, Guards{})

	for _, name := range []string{"squashed", "picked"} {
		if got[name].Merged != MergedPatch || keptBranch(t, repo, name) {
			t.Errorf("%s: want deleted as %q, got %+v", name, MergedPatch, got[name])
		}
	}
}

// A branch with one commit that never reached main is not a patch match.
func TestSweep_KeepsPartlyPickedBranch(t *testing.T) {
	repo := sweepRepo(t)
	tip := branchWith(t, repo, "partly", "p1.txt", "p2.txt")
	commitFile(t, repo, "first.txt")
	gitRun(t, repo, "cherry-pick", tip+"~1")

	got := sweep(t, repo, true, Guards{})["partly"]

	if !keptBranch(t, repo, "partly") || got.Reason != "not merged" {
		t.Errorf("got %+v", got)
	}
}

func TestOpenPRs_AsksGh(t *testing.T) {
	repo := newRepo(t)
	bin := t.TempDir()
	script := "#!/bin/sh\necho '[{\"number\":7,\"headRefName\":\"topic\"}]'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	if prs, err := defaultGhOpenPRs(repo); err != nil || len(prs) != 0 {
		t.Errorf("no GitHub remote: %v, %v", prs, err)
	}
	gitRun(t, repo, "remote", "add", "origin", "https://github.com/o/r.git")
	prs, err := defaultGhOpenPRs(repo)
	if err != nil || prs["topic"] != 7 {
		t.Errorf("got %v, %v", prs, err)
	}
}

// Deleting an alias such as master -> main would delete the branch it names.
func TestSweep_LeavesABranchAliasAlone(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "feature/feat-aaaaaaa1")
	gitRun(t, repo, "symbolic-ref", "refs/heads/alias", "refs/heads/feature/feat-aaaaaaa1")
	g := Guards{ItemStatus: func(id string) string { return map[string]string{"feat-aaaaaaa1": "in-progress"}[id] }}

	got := sweep(t, repo, true, g)

	if !keptBranch(t, repo, "feature/feat-aaaaaaa1") || !keptBranch(t, repo, "alias") {
		t.Errorf("a branch was deleted through its alias: %+v", got)
	}
}
