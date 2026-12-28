package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func linkedGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// linkedRepo is a repository with one commit and, at wt, a linked worktree on
// a branch whose name has slashes.
func linkedRepo(t *testing.T, initArgs ...string) (root, wt string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, wt = filepath.Join(base, "repo"), filepath.Join(base, "wt")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	linkedGit(t, root, append([]string{"init", "-q", "-b", "main"}, initArgs...)...)
	linkedGit(t, root, "commit", "-q", "--allow-empty", "-m", "init")
	linkedGit(t, root, "worktree", "add", "-q", wt, "-b", "delegate/team/w1")
	return root, wt
}

func TestWorkerGitRoots_FourFoldersAndNothingElse(t *testing.T) {
	root, wt := linkedRepo(t)
	c, err := LinkedCheckout(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.WorkerGitRoots(true)
	if err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(root, ".git")
	want := []string{filepath.Join(git, "objects"), filepath.Join(git, "refs"), filepath.Join(git, "logs"), filepath.Join(git, "worktrees", "wt")}
	if !slices.Equal(got, want) || c.Top != wt {
		t.Fatalf("roots %v top %s, want %v %s", got, c.Top, want, wt)
	}
}

func TestWorkerGitRoots_MakesAMissingLogsFolder(t *testing.T) {
	root, wt := linkedRepo(t)
	logs := filepath.Join(root, ".git", "logs")
	if err := os.RemoveAll(logs); err != nil {
		t.Fatal(err)
	}
	c, err := LinkedCheckout(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.WorkerGitRoots(true)
	if err != nil || !slices.Contains(got, logs) {
		t.Fatalf("roots %v err %v", got, err)
	}
	if fi, err := os.Stat(logs); err != nil || !fi.IsDir() {
		t.Fatalf("logs folder not made: %v", err)
	}
}

func TestWorkerGitRoots_ReftableGetsNone(t *testing.T) {
	if exec.Command("git", "init", "-q", "--ref-format=reftable", t.TempDir()).Run() != nil {
		t.Skip("this git has no reftable")
	}
	root, wt := linkedRepo(t, "--ref-format=reftable")
	c, err := LinkedCheckout(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.WorkerGitRoots(true); !errors.Is(err, ErrReftable) || len(got) != 0 {
		t.Fatalf("roots %v err %v", got, err)
	}
}

func TestLinkedCheckout_Refusals(t *testing.T) {
	root, wt := linkedRepo(t)
	_, other := linkedRepo(t)
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"main": root, "folder of main": sub} {
		if _, err := LinkedCheckout(root, dir); !errors.Is(err, ErrNotLinked) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := LinkedCheckout(root, other); !errors.Is(err, ErrForeignCheckout) {
		t.Errorf("another project's worktree: %v", err)
	}
	// A .git file that names a real worktree of the project is still not that worktree.
	forged := t.TempDir()
	data, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(forged, ".git"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkedCheckout(root, forged); !errors.Is(err, ErrForeignCheckout) {
		t.Errorf("forged .git file: %v", err)
	}
	// A project that is itself a linked worktree is its own main checkout.
	if _, err := LinkedCheckout(wt, wt); !errors.Is(err, ErrNotLinked) {
		t.Errorf("project in a linked worktree: %v", err)
	}
}

func TestWorkerGitRoots_RefusesALinkedFolder(t *testing.T) {
	for _, name := range []string{"objects", "refs", "logs", "dangling logs"} {
		root, wt := linkedRepo(t)
		git := filepath.Join(root, ".git")
		folder, target := filepath.Join(git, strings.TrimPrefix(name, "dangling ")), filepath.Join(git, "hooks")
		if name == "dangling logs" {
			target = filepath.Join(git, "hooks", "later")
		}
		if name == "objects" || name == "refs" { // git still has to open the repository
			target = filepath.Join(git, "moved-"+name)
			if err := os.Rename(folder, target); err != nil {
				t.Fatal(err)
			}
		} else if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, folder); err != nil {
			t.Fatal(err)
		}
		c, err := LinkedCheckout(root, wt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, makeLogs := range []bool{true, false} {
			if got, err := c.WorkerGitRoots(makeLogs); !errors.Is(err, ErrLinkedGitFolder) || len(got) != 0 {
				t.Errorf("%s, makeLogs %v: roots %v err %v", name, makeLogs, got, err)
			}
		}
	}
}

// A .git file copied or linked from another worktree of the project would hand
// this folder that worktree's git dir.
func TestLinkedCheckout_GitDirMustPointBack(t *testing.T) {
	root, wt := linkedRepo(t)
	other := filepath.Join(filepath.Dir(wt), "other")
	linkedGit(t, root, "worktree", "add", "-q", other, "-b", "delegate/w2")
	theirs, err := os.ReadFile(filepath.Join(other, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), theirs, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkedCheckout(root, wt); !errors.Is(err, ErrForeignCheckout) {
		t.Errorf("copied .git file: %v", err)
	}
	if err := os.Remove(filepath.Join(wt, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".git"), filepath.Join(wt, ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkedCheckout(root, wt); !errors.Is(err, ErrForeignCheckout) {
		t.Errorf("linked .git file: %v", err)
	}
}
