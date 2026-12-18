package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// commitText writes text to name and commits it.
func commitText(t *testing.T, repo, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", name)
	gitRun(t, repo, "commit", "-q", "-m", "write "+name)
}

// fakeGh puts a gh on PATH that answers every call with json.
func fakeGh(t *testing.T, json string) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\ncat <<'EOF'\n" + json + "\nEOF\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func wantKeptUnmerged(t *testing.T, repo, branch string) {
	t.Helper()
	got := sweep(t, repo, true, Guards{})[branch]
	if !keptBranch(t, repo, branch) || got.Delete || got.Merged != MergedNot {
		t.Errorf("%s must stay as not merged: %+v", branch, got)
	}
}

// Whitespace inside a string literal changes what the program does.
func TestSweep_KeepsBranchThatDiffersOnlyInWhitespace(t *testing.T) {
	repo := sweepRepo(t)
	gitRun(t, repo, "checkout", "-q", "-b", "topic")
	commitText(t, repo, "m.txt", "message = \"a b\"\n")
	gitRun(t, repo, "checkout", "-q", "main")
	commitText(t, repo, "m.txt", "message = \"ab\"\n")

	wantKeptUnmerged(t, repo, "topic")
}

// Main holds both commits the merge joined, but not the file the merge added.
func TestSweep_KeepsBranchWhoseMergeAddsWork(t *testing.T) {
	repo := sweepRepo(t)
	side := branchWith(t, repo, "side", "side.txt")
	topic := branchWith(t, repo, "topic", "topic.txt")
	gitRun(t, repo, "checkout", "-q", "topic")
	gitRun(t, repo, "merge", "-q", "--no-ff", "--no-commit", "side")
	commitFile(t, repo, "merge-only.txt")
	gitRun(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "first.txt") // or the picks would recreate the same commits
	gitRun(t, repo, "cherry-pick", side, topic)

	wantKeptUnmerged(t, repo, "topic")
}

// The default branch can be force-pushed between the check and the delete, so
// a tip it held is saved like any other.
func TestSweep_SavesTipThatTheDefaultBranchDrops(t *testing.T) {
	repo := sweepRepo(t)
	base := gitRun(t, repo, "rev-parse", "main")
	tip := mergedBranch(t, repo, "topic")
	calls := 0
	load := func() (Guards, error) {
		if calls++; calls == 2 { // after the listing, before the delete
			gitRun(t, repo, "reset", "-q", "--hard", base)
		}
		return Guards{}, nil
	}

	if _, err := SweepBranches(repo, true, load); err != nil {
		t.Fatal(err)
	}

	if keptBranch(t, repo, "topic") {
		return // keeping the branch is safe too
	}
	if saved := gitRun(t, repo, "for-each-ref", "--contains", tip); saved == "" {
		t.Error("no ref holds the deleted branch's commit")
	}
}

// An item can start while the sweep is deleting other branches.
func TestSweep_KeepsItemStartedDuringTheSweep(t *testing.T) {
	repo := sweepRepo(t)
	mergedBranch(t, repo, "a-first")
	mergedBranch(t, repo, "feature/feat-aaaaaaa1")
	load := func() (Guards, error) {
		started := !keptBranch(t, repo, "a-first")
		return Guards{ItemStatus: func(string) string {
			if started {
				return "in-progress"
			}
			return ""
		}}, nil
	}

	if _, err := SweepBranches(repo, true, load); err != nil {
		t.Fatal(err)
	}

	if keptBranch(t, repo, "a-first") {
		t.Error("the first branch should be deleted")
	}
	if !keptBranch(t, repo, "feature/feat-aaaaaaa1") {
		t.Error("branch deleted although its item had started")
	}
}

func TestMergedPR_CountsOnlyIntoTheDefaultBranch(t *testing.T) {
	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", "https://github.com/o/r.git")
	tip := branchWith(t, repo, "topic", "t.txt")
	for base, want := range map[string]bool{"main": true, "release": false} {
		fakeGh(t, `[{"number":7,"headRefOid":"`+tip+`","baseRefName":"`+base+`"}]`)
		if _, merged, err := defaultGhMergedPR(repo, "topic", tip); err != nil || merged != want {
			t.Errorf("base %s: merged = %v, %v, want %v", base, merged, err, want)
		}
	}
}

func TestOpenPRs_AsksForAnyGitHubRemote(t *testing.T) {
	repo := newRepo(t)
	fakeGh(t, `[{"number":7,"headRefName":"topic"}]`)
	gitRun(t, repo, "remote", "add", "upstream", "https://github.com/o/r.git")
	prs, err := defaultGhOpenPRs(repo)
	if err != nil || prs["topic"] != 7 {
		t.Errorf("got %v, %v", prs, err)
	}
}

// GH_REPO points gh at another repository, whose pull requests say nothing here.
func TestGitHubLookupsIgnoreGH_REPO(t *testing.T) {
	repo := newRepo(t)
	fakeGh(t, "[]")
	bin := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0]
	script := "#!/bin/sh\nif [ -n \"$GH_REPO\" ]; then echo '[]'; else echo '[{\"number\":7,\"headRefName\":\"topic\",\"headRefOid\":\"abc\",\"baseRefName\":\"main\"}]'; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_REPO", "someone/else")
	gitRun(t, repo, "remote", "add", "origin", "https://github.com/o/r.git")
	if prs, err := defaultGhOpenPRs(repo); err != nil || prs["topic"] != 7 {
		t.Errorf("open: %v, %v", prs, err)
	}
	if pr, ok, err := defaultGhMergedPR(repo, "topic", "abc"); err != nil || !ok || pr != 7 {
		t.Errorf("merged: %d, %v, %v", pr, ok, err)
	}
}

// A symbolic ref in the place of the archive or the branch leads to another
// ref, which must not change.
func TestSweepWritesAndDeletesNoOtherRef(t *testing.T) {
	repo := sweepRepo(t)
	branchWith(t, repo, "other", "o.txt")
	mergedBranch(t, repo, "done")
	other, _ := git(repo, "rev-parse", "other")
	tip, _ := git(repo, "rev-parse", "done")
	archive := archivePrefix + "done/" + tip
	gitRun(t, repo, "symbolic-ref", archive, "refs/heads/other")
	sweep(t, repo, true, Guards{})
	if now, _ := git(repo, "rev-parse", "refs/heads/other"); now != other {
		t.Errorf("the archive moved another branch to %s", now)
	}
	if saved, _ := git(repo, "rev-parse", archive); saved != tip {
		t.Errorf("archived %s, want %s", saved, tip)
	}
	gitRun(t, repo, "symbolic-ref", "refs/heads/alias", "refs/heads/other")
	_ = DeleteBranchAt(repo, "alias", other)
	if !keptBranch(t, repo, "other") {
		t.Error("deleting the alias deleted the branch it names")
	}
}

// "No GitHub remote" lets the sweep go on without asking for pull requests.
func TestPullRequestLookupsFailWhenTheRemotesCannotBeRead(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := defaultGhOpenPRs(missing); err == nil {
		t.Error("open: no error")
	}
	if _, _, err := defaultGhMergedPR(missing, "topic", "abc"); err == nil {
		t.Error("merged: no error")
	}
}
