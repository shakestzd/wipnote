package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// recordStderr collects what the code under test prints to stderr.
func recordStderr(t *testing.T) *strings.Builder {
	t.Helper()
	var buf strings.Builder
	orig := stderr
	stderr = &buf
	t.Cleanup(func() { stderr = orig })
	return &buf
}

func gitCommitPaths(t *testing.T, repoRoot string, paths ...string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A", "--"}, {"commit", "-qm", "by hand", "--"}} {
		full := append(append([]string{"-C", repoRoot}, args...), paths...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", full, err, out)
		}
	}
}

// TestCommitWriters_RejectedCommitIsNotSuccess: every direct writer used to read
// a hook's "nothing to commit" as an artifact that was already committed.
func TestCommitWriters_RejectedCommitIsNotSuccess(t *testing.T) {
	const rel = ".wipnote/features/feat-hook.html"
	for name, commit := range map[string]func(wipnoteDir string) (reported bool){
		"artifact": func(dir string) bool {
			warned := recordStderr(t)
			return commitWipnotePath(dir, rel, "msg") != nil || warned.Len() > 0
		},
		"strict": func(dir string) bool {
			_, err := commitWipnoteArtifactStrict(dir, "feature", "feat-hook", "complete")
			return err != nil
		},
		"recap": func(dir string) bool {
			writeStoreFile(t, filepath.Dir(dir), ".wipnote/recaps/r1.html", "<p></p>")
			warned := recordStderr(t)
			return commitRecapArtifact(dir, "r1") != nil || warned.Len() > 0
		},
		"sync": func(dir string) bool {
			warned := recordStderr(t)
			n, err := runSync(dir, false, &strings.Builder{})
			return err != nil || (n > 0 && warned.Len() > 0)
		},
	} {
		t.Run(name, func(t *testing.T) {
			repoRoot, _ := setupFlushRepo(t)
			writeStoreFile(t, repoRoot, rel, "<article></article>")
			installHook(t, repoRoot, "pre-commit", `echo "nothing to commit"; exit 1`)
			if !commit(filepath.Join(repoRoot, ".wipnote")) {
				t.Error("the rejected commit was reported as a success")
			}
		})
	}
}

// TestPathsCommitted covers the states a failed commit can leave a path in.
func TestPathsCommitted(t *testing.T) {
	repoRoot, _ := setupFlushRepo(t)
	const kept, removed, ignored = ".wipnote/bugs/kept.html", ".wipnote/bugs/removed.html", ".wipnote/bugs/ignored.html"
	writeStoreFile(t, repoRoot, kept, "x")
	writeStoreFile(t, repoRoot, removed, "x")
	writeStoreFile(t, repoRoot, ".gitignore", ignored+"\n")
	gitCommitPaths(t, repoRoot, kept, removed, ".gitignore")
	writeStoreFile(t, repoRoot, ignored, "x")
	if err := os.Remove(filepath.Join(repoRoot, removed)); err != nil {
		t.Fatal(err)
	}

	if pathsCommitted(repoRoot, kept, removed) {
		t.Error("a deletion that is not committed yet counts as committed")
	}
	gitCommitPaths(t, repoRoot, removed)
	if !pathsCommitted(repoRoot, kept, removed, filepath.Join(repoRoot, kept)) {
		t.Error("a committed file and a committed deletion should both count")
	}
	for _, rel := range []string{ignored, ".wipnote/bugs/never.html"} {
		if pathsCommitted(repoRoot, kept, rel) {
			t.Errorf("%s was never committed", rel)
		}
	}
}

// TestOutboxCommitter_UnsearchableRepoKeepsIntent: with no search permission on
// the folder, nobody can tell whether a repository is there. That is a failure,
// not a folder without one.
func TestOutboxCommitter_UnsearchableRepoKeepsIntent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	repoRoot, _ := setupFlushRepo(t)
	if err := os.Chmod(repoRoot, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(repoRoot, 0o755) }) //nolint:errcheck
	err := outboxCommitter(commitqueue.Intent{
		RepoRoot: repoRoot, RelPaths: []string{".wipnote/features/feat-1.html"}, Message: "wipnote: start feat-1",
	})
	if err == nil {
		t.Error("an inaccessible repo must not be reported as a finished commit")
	}
}

// TestFlushAndSyncAgreeOnFiles: flush sends the operator to sync, so sync has to
// list the same files. That includes a project below the top of its repository.
func TestFlushAndSyncAgreeOnFiles(t *testing.T) {
	top, _ := setupFlushRepo(t)
	for _, root := range []string{top, filepath.Join(top, "app")} {
		const want = ".wipnote/bugs/bug-1.html"
		writeStoreFile(t, root, want, "<article></article>")
		writeStoreFile(t, root, want+".lock", "")
		flush, err := uncommittedStoreFiles(root, nil)
		if err != nil {
			t.Fatal(err)
		}
		sync, err := dirtyWipnoteFiles(root)
		if err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string][]string{"flush": flush, "sync": sync} {
			if len(got) != 1 || got[0] != want {
				t.Errorf("%s in %s lists %v, want only %s", name, root, got, want)
			}
		}
		if n, err := runSync(filepath.Join(root, ".wipnote"), false, &strings.Builder{}); err != nil || n != 1 {
			t.Fatalf("runSync = %d, %v", n, err)
		}
		if !pathInHEAD(root, want) {
			t.Errorf("sync did not commit %s in %s", want, root)
		}
	}
}

// TestUncommittedStoreFiles_IntentPathSpelling: an intent covers its file however
// the path was written.
func TestUncommittedStoreFiles_IntentPathSpelling(t *testing.T) {
	repoRoot, _ := setupFlushRepo(t)
	writeStoreFile(t, repoRoot, ".wipnote/features/feat-1.html", "<article></article>")
	for _, spelling := range []string{"./.wipnote/features/feat-1.html", ".wipnote/./features/feat-1.html", `.wipnote\features\feat-1.html`} {
		got, err := uncommittedStoreFiles(repoRoot, []string{spelling})
		if err != nil || len(got) != 0 {
			t.Errorf("%q does not cover its file: %v, %v", spelling, got, err)
		}
	}
}

// TestCommitWriters_FileChangedAfterCommit: a post-commit hook can change the
// file again, so a commit that ran is not proof that the file is committed.
func TestCommitWriters_FileChangedAfterCommit(t *testing.T) {
	const feature, recap, plan = ".wipnote/features/feat-again.html", ".wipnote/recaps/r1.html", ".wipnote/plans/p1.html"
	for name, tc := range map[string]struct {
		rel    string
		commit func(wipnoteDir string) error
	}{
		"artifact": {feature, func(dir string) error { return commitWipnotePath(dir, feature, "msg") }},
		"recap":    {recap, func(dir string) error { return commitRecapArtifact(dir, "r1") }},
		"plan": {plan, func(dir string) error {
			return commitStorePaths(filepath.Dir(dir), "autocommit", "msg", filepath.Join(filepath.Dir(dir), plan))
		}},
		"sync": {feature, func(dir string) error {
			var out strings.Builder
			_, err := runSync(dir, false, &out)
			if out.Len() > 0 {
				t.Errorf("sync claims success: %s", out.String())
			}
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			repoRoot, _ := setupFlushRepo(t)
			writeStoreFile(t, repoRoot, tc.rel, "<p></p>")
			installHook(t, repoRoot, "post-commit", `echo "<!-- later -->" >> `+tc.rel)
			warned := recordStderr(t)
			if err := tc.commit(filepath.Join(repoRoot, ".wipnote")); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(warned.String(), tc.rel) {
				t.Errorf("no warning names the file that is dirty again: %q", warned.String())
			}
		})
	}
}
