package paths_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// A folder in no repository is an answer. A git that fails is not.
func TestCheckoutTellsNoRepositoryFromAFailure(t *testing.T) {
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(base, "home"))
	repo, tree, bare, gone := filepath.Join(base, "repo"), filepath.Join(base, "tree"), filepath.Join(base, "bare"), filepath.Join(base, "gone")
	git(base, "init", "-q", repo)
	git(repo, "commit", "-qm", "x", "--allow-empty")
	git(repo, "worktree", "add", "-q", tree)
	git(base, "init", "-q", "--bare", bare)
	check := func(name, dir, wantRoot, wantMain string, fails bool) {
		t.Helper()
		root, main, err := paths.Checkout(dir)
		if root != wantRoot || main != wantMain || (err != nil) != fails {
			t.Errorf("%s: %q %q %v", name, root, main, err)
		}
	}
	check("a linked worktree", tree, tree, repo, false)
	// A bare repository has no main worktree, and its parent is any folder.
	for name, parent := range map[string]string{"in home": filepath.Join(base, "home"), "elsewhere": filepath.Join(base, "else")} {
		at, linked := filepath.Join(parent, "repo.git"), filepath.Join(base, "linked "+name)
		git(base, "clone", "-q", "--bare", repo, at)
		git(at, "worktree", "add", "-q", "-b", "b", linked)
		check("a worktree of a bare repository "+name, linked, linked, "", false)
	}
	check("a plain folder", base, "", "", false)
	check("a missing folder", gone, "", "", false)
	check("a bare repository", bare, "", "", false)
	check("no folder", "", "", "", false)

	if err := os.Rename(repo, gone); err != nil {
		t.Fatal(err)
	}
	check("a worktree without its main checkout", tree, "", "", true)
	if paths.CheckoutRoot(tree) != "" || paths.MainRepoRoot(tree) != "" {
		t.Error("the callers without an error see no repository, as before")
	}
	t.Setenv("PATH", t.TempDir())
	check("no git", gone, "", "", true)
}
