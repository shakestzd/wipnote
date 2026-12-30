package claudesettings

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// A submodule is a checkout of its own for Claude Code. The store of wipnote
// belongs to its superproject.
func TestFilesOfASubmodule(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir()) // on macOS it is below a link
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		args = append([]string{"-C", filepath.Join(base, dir), "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)
		cmd := exec.Command("git", args...)
		cmd.Env = paths.GitEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	for _, name := range []string{"lib", "super"} {
		git("", "init", "-q", name)
		git(name, "commit", "-qm", "x", "--allow-empty")
	}
	git("super", "submodule", "--quiet", "add", filepath.Join(base, "lib"), "sub")
	git("super/sub", "worktree", "add", "-q", filepath.Join(base, "tree"))
	super, sub, tree := filepath.Join(base, "super"), filepath.Join(base, "super/sub"), filepath.Join(base, "tree")
	for _, root := range []string{sub, tree} {
		deep := filepath.Join(root, "deep")
		if err := os.Mkdir(deep, 0o700); err != nil {
			t.Fatal(err)
		}
		files, err := Files(deep)
		if err != nil || !slices.Contains(files, filepath.Join(root, File)) || !slices.Contains(files, filepath.Join(sub, LocalFile)) {
			t.Errorf("%s: %q %v", deep, files, err)
		}
		if slices.Contains(files, filepath.Join(super, LocalFile)) {
			t.Errorf("%s: a session there does not read the superproject: %q", deep, files)
		}
	}
	for _, key := range []string{"core.worktree", "core.bare"} {
		t.Run("git cannot read "+key, func(t *testing.T) {
			failGitConfig(t, key)
			if files, err := Files(tree); err == nil {
				t.Errorf("a list that can lack the rules of %s needs an error: %q", sub, files)
			}
		})
	}
	if got := paths.MainRepoRoot(filepath.Join(sub, "deep")); got != super {
		t.Errorf("the store of a submodule is at %q, want %q", got, super)
	}
}

// failGitConfig puts a git first in the PATH that fails only to read key. Without
// core.worktree the main worktree comes from the lookups after it.
func failGitConfig(t *testing.T, key string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$*\" in\n*'config '*" + key + ") echo 'fatal: broken here' >&2; exit 128 ;;\n"
	if key == "core.bare" {
		script += "*'config '*core.worktree) exit 1 ;;\n"
	}
	script += "esac\nexec '" + real + "' \"$@\"\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
