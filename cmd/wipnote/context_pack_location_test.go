package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/models"
)

func locationFixture(t *testing.T) (string, string, *models.Node, func() string) {
	t.Helper()
	n := &models.Node{ID: fmt.Sprintf("feat-%08x", 12345)}
	root, _ := setupLinkCommitRepo(t, n.ID, "features")
	isolateProjectDir(t, root)
	t.Chdir(root)
	root, _ = filepath.EvalSymlinks(root)

	// Keep the second checkout inside a directory owned by this test.
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	tree := filepath.Join(parent, "side tree")
	runGitBatchTest(t, root, "worktree", "add", "-b", "topic", tree)
	return root, tree, n, func() string {
		return captureStdout(t, func() {
			if err := runContextPack(context.Background(), n.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkLocation(t *testing.T, out string, want ...string) {
	t.Helper()
	_, section, ok := strings.Cut(out, "## Where the work lives")
	if !ok {
		t.Fatal("missing Where the work lives")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, s := range want {
		if !strings.Contains(section, s) {
			t.Errorf("missing %q in %s", s, section)
		}
	}
}

func TestContextPackLocationLinked(t *testing.T) {
	root, tree, n, pack := locationFixture(t)
	for i := 0; i < 21; i++ {
		writeMergeRepoFile(t, tree, fmt.Sprintf("file%02d", i), "content")
	}
	runGitBatchTest(t, tree, "update-index", "--add", "--", "file00")
	runGitBatchTest(t, tree, "commit", "-m", "first")
	first := runGitBatchTest(t, tree, "rev-parse", "HEAD")
	runGitBatchTest(t, tree, append([]string{"update-index", "--add", "--"}, strings.Fields(runGitBatchTest(t, tree, "ls-files", "--others"))...)...)
	runGitBatchTest(t, tree, "commit", "-m", "checkpoint")
	sha := runGitBatchTest(t, tree, "rev-parse", "HEAD")
	for _, id := range []string{sha, first} {
		if err := runLinkCommit("feature", n.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 21; i++ {
		writeMergeRepoFile(t, tree, fmt.Sprintf("dirty%02d", i), "change")
	}
	out := pack()
	checkLocation(t, out, "Branch: topic", "Worktree: "+tree, sha[:8]+" checkpoint", "not merged", "Changed files (21)", "file00", "file19", "Uncommitted files (21)", "dirty19")
	if strings.Contains(out, "file20") || strings.Contains(out, "dirty20") {
		t.Fatal("file cap exceeded")
	}
	runGitBatchTest(t, root, "merge", "--ff-only", "topic")
	checkLocation(t, pack(), "Merged into main: yes", "Worktree: unknown", "Branch guesses: main, topic")
}

func TestContextPackLocationGuess(t *testing.T) {
	for _, msg := range []string{"fix %s", "fix\n\nRefs: %s"} {
		root, tree, n, pack := locationFixture(t)
		runGitBatchTest(t, tree, "commit", "--allow-empty", "-m", fmt.Sprintf(msg, n.ID))
		runGitBatchTest(t, root, "commit", "--allow-empty", "-m", "other", "-m", "Discussion mentions "+n.ID)
		writeMergeRepoFile(t, tree, "unrelated", "change")
		checkLocation(t, pack(), "guess", "Branch: topic", tree, "Uncommitted files: unknown")
	}
}

func TestContextPackLocationUnknown(t *testing.T) {
	_, _, _, pack := locationFixture(t)
	t.Setenv("PATH", t.TempDir())
	checkLocation(t, pack(), "Branch: unknown", "Worktree: unknown", "Commit: unknown", "Merged into unknown: unknown", "Changed files: unknown", "Uncommitted files: unknown")
}

func TestContextPackLocationRecordedBranch(t *testing.T) {
	root, tree, n, pack := locationFixture(t)
	branch, err := gitlink.NewBranch(root, n.ID, "feature", "main")
	if err != nil {
		t.Fatal(err)
	}
	runGitBatchTest(t, tree, "branch", "-m", branch)
	runGitBatchTest(t, tree, "commit", "--allow-empty", "-m", "work without a trailer")
	checkLocation(t, pack(), "Branch: "+branch, tree, "work without a trailer")
}

func TestContextPackLocationTimeout(t *testing.T) {
	root, _, _, _ := locationFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := workLocation(ctx, root, filepath.Join(root, ".wipnote"), &models.Node{ID: "missing"})
	checkLocation(t, out, "Branch: unknown", "Worktree: unknown", "Commit: unknown", "Merged into unknown: unknown")
}

func TestContextPackLocationAmbiguous(t *testing.T) {
	root, tree, n, pack := locationFixture(t)
	runGitBatchTest(t, tree, "commit", "--allow-empty", "-m", "checkpoint")
	if err := runLinkCommit("feature", n.ID, runGitBatchTest(t, tree, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}
	runGitBatchTest(t, root, "merge", "--ff-only", "topic")
	other := filepath.Join(t.TempDir(), "other")
	runGitBatchTest(t, root, "worktree", "add", "-b", "aaa", other)
	writeMergeRepoFile(t, other, "unrelated", "change")
	out := pack()
	checkLocation(t, out, "Branch: unknown (several branches hold this commit)", "Branch guesses: aaa, main, topic", "Worktree: unknown")
	if strings.Contains(out, "unrelated") {
		t.Fatal("listed an unrelated dirty file")
	}
}
