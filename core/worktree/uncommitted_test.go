package worktree

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// hideEdit sets flag on a.txt and then runs change on it.
func hideEdit(t *testing.T, path, flag string, change func(file string) error) {
	t.Helper()
	gitRun(t, path, "update-index", flag, "a.txt")
	if err := change(filepath.Join(path, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if out := gitRun(t, path, "status", "--porcelain"); out != "" {
		t.Skipf("git shows the edit itself: %s", out)
	}
}

// rewrite changes the content but not the size or the time stamp.
func rewrite(file string) error {
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	return errors.Join(os.WriteFile(file, []byte("b\n"), 0o644), os.Chtimes(file, info.ModTime(), info.ModTime()))
}

func TestHiddenEdits(t *testing.T) {
	for name, c := range map[string]struct {
		flag   string
		change func(string) error
		want   int
	}{
		"assume-unchanged edit":      {"--assume-unchanged", rewrite, 1},
		"skip-worktree edit":         {"--skip-worktree", rewrite, 1},
		"skip-worktree mode change":  {"--skip-worktree", func(f string) error { return os.Chmod(f, 0o755) }, 1},
		"skip-worktree file absent":  {"--skip-worktree", os.Remove, 0},
		"flagged file left as it is": {"--assume-unchanged", func(string) error { return nil }, 0},
		"same content written again": {"--skip-worktree", func(f string) error { return os.WriteFile(f, []byte("a\n"), 0o644) }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newRepo(t)
			hideEdit(t, repo, c.flag, c.change)
			got, err := HiddenEdits(repo)
			if err != nil || len(got) != c.want {
				t.Errorf("HiddenEdits = %v, %v; want %d", got, err, c.want)
			}
			if tag := gitRun(t, repo, "ls-files", "-v", "a.txt"); tag[0] == 'H' {
				t.Error("the check cleared the flag in the real index")
			}
		})
	}
}

// Git status shows none of these edits, so each removal must ask for them.
func TestRemovals_KeepHiddenEdits(t *testing.T) {
	noGH(t)
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		repo := newRepo(t)
		lane, _ := mergedLane(t, repo, "abcabca1")
		hideEdit(t, lane, flag, rewrite)
		entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{}))
		if err != nil {
			t.Fatal(err)
		}
		if e := find(t, entries, lane); e.Removable || !e.Tracked || e.Action != "" {
			t.Errorf("%s: entry = %+v, want kept", flag, e)
		}
		if state, err := InspectCleanupState(repo, lane); err != nil || state.Removable() {
			t.Errorf("%s: InspectCleanupState = %+v, %v; want not removable", flag, state, err)
		}
		if err := RemoveManagedWorktree(repo, lane); err == nil {
			t.Errorf("%s: RemoveManagedWorktree removed it", flag)
		}
		worker := filepath.Join(repo, ".claude", "worktrees", "worker")
		base, err := CreateOnNewBranch(repo, worker, "delegate/worker", "HEAD", io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		hideEdit(t, worker, flag, rewrite)
		if r := RemoveIfClean(repo, worker, "delegate/worker", base, storeOf(repo), nil); !r.Kept {
			t.Errorf("%s: RemoveIfClean removed it", flag)
		}
		for _, p := range []string{lane, worker} {
			if got, err := os.ReadFile(filepath.Join(p, "a.txt")); err != nil || string(got) != "b\n" {
				t.Errorf("%s: edit in %s lost: %q, %v", flag, p, got, err)
			}
		}
	}
}

// A sparse checkout leaves files out on purpose. That alone keeps nothing.
func TestClean_RemovesSparseCheckout(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	lane, _ := mergedLane(t, repo, "abcabca2")
	hideEdit(t, lane, "--skip-worktree", os.Remove)
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{}))
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, lane); e.Action != "removed" {
		t.Errorf("entry = %+v, want removed", e)
	}
}
