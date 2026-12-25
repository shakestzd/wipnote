package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// noAccess gives dir only the permissions mode has until the test ends.
func noAccess(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// repoAlone is guardRepo with its own home, and with no flag or variable that
// names a store: those have a check of their own.
func repoAlone(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	root := guardRepo(t)
	projectDirFlag = ""
	return root
}

func wantCleanRefused(t *testing.T, root, name string) {
	t.Helper()
	_, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes")
	if err == nil || !strings.Contains(err.Error(), "cannot tell which work is live") {
		t.Errorf("%s: err = %v, want a refusal over the store", name, err)
	}
	if _, err := os.Stat(filepath.Join(root, "wt")); err != nil {
		t.Errorf("%s: worktree removed: %v", name, err)
	}
}

// A store that is there but cannot be read lists live work clean cannot see.
func TestWorktreeCleanCmd_RefusesAStoreItCannotRead(t *testing.T) {
	remove := func(t *testing.T, path string) {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
	shadow := func(t *testing.T, root string) string {
		remove(t, filepath.Join(root, ".wipnote"))
		dir := paths.ShadowRootFor(root)
		guardItem(t, filepath.Join(dir, ".wipnote"), "feat-aaaaaaa1", "in-progress")
		return dir
	}
	for name, arrange := range map[string]func(t *testing.T, root string){
		"no search permission": func(t *testing.T, root string) { noAccess(t, filepath.Join(root, ".wipnote"), 0o600) },
		"no store marker": func(t *testing.T, root string) {
			remove(t, filepath.Join(root, ".wipnote", "features"))
		},
		"dangling link": func(t *testing.T, root string) {
			remove(t, filepath.Join(root, ".wipnote"))
			if err := os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, ".wipnote")); err != nil {
				t.Fatal(err)
			}
		},
		"app-owned, no search permission": func(t *testing.T, root string) { noAccess(t, shadow(t, root), 0) },
		"app-owned, no project file":      func(t *testing.T, root string) { shadow(t, root) },
		"folder of app-owned stores": func(t *testing.T, root string) {
			shadow(t, root)
			noAccess(t, paths.ProjectsDir(), 0)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := repoAlone(t)
			arrange(t, root)
			wantCleanRefused(t, root, name)
		})
	}
}

func TestWorktreeCleanCmd_RunsWithoutAnyStore(t *testing.T) {
	root := repoAlone(t)
	if err := os.RemoveAll(filepath.Join(root, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "wt")); !os.IsNotExist(err) {
		t.Errorf("worktree still present: %v", err)
	}
}

func TestWorktreeCleanCmd_SaysThatTheBranchStayed(t *testing.T) {
	root := guardRepo(t)
	// Git cannot delete a branch whose lock file is taken.
	writeGuardFile(t, filepath.Join(root, ".git", "refs", "heads", "scratch.lock"), "")
	out, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "wt")); !os.IsNotExist(err) {
		t.Errorf("worktree still present: %v", err)
	}
	if err := exec.Command("git", "-C", root, "rev-parse", "--verify", "-q", "refs/heads/scratch").Run(); err != nil {
		t.Errorf("branch deleted: %v", err)
	}
	if !strings.Contains(out, "Removed: wt") || !strings.Contains(out, "branch kept") {
		t.Errorf("output does not say the branch stayed:\n%s", out)
	}
}
