package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
)

// codexWorktreeProject is a project with a store and a linked worktree, seen
// by a delegate worker with an empty Codex home.
func codexWorktreeProject(t *testing.T) (root, wt string) {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("HC_TERMINAL_ID", "")
	t.Setenv(hooks.DelegateRunEnv, "dlg-0123456789ab")
	old := codexHelpFn
	codexHelpFn = func(string) (string, error) { return "--add-dir", nil }
	t.Cleanup(func() { codexHelpFn = old })
	base := resolvedPath(t.TempDir())
	root, wt = filepath.Join(base, "repo"), filepath.Join(base, "repo", ".claude", "worktrees", "w1")
	if err := os.MkdirAll(filepath.Join(root, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitForCodexWT(t, root, "init", "-q", "-b", "main")
	gitForCodexWT(t, root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	gitForCodexWT(t, root, "worktree", "add", "-q", wt, "-b", "delegate/w1")
	return root, wt
}

func codexWorktreeRootsFor(root, dir string, extra ...string) []string {
	opts := codexLaunchOpts{ProjectRoot: dir, WorktreeRoot: dir, WipnoteRoot: root, ExtraArgs: extra}
	applyCodexHostFlags("codex", &opts)
	return opts.WritableRoots
}

func TestCodexWorktreeWorker_GetsStoreAndNarrowGitRoots(t *testing.T) {
	root, wt := codexWorktreeProject(t)
	git := filepath.Join(root, ".git")
	want := []string{filepath.Join(root, ".wipnote"), filepath.Join(git, "objects"), filepath.Join(git, "refs"),
		filepath.Join(git, "logs"), filepath.Join(git, "worktrees", "w1")}
	if got := codexWorktreeRootsFor(root, wt); !slices.Equal(got, want) {
		t.Fatalf("roots %v, want %v", got, want)
	}
	// From a folder inside the worktree the whole checkout is writable too.
	sub := filepath.Join(wt, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := codexWorktreeRootsFor(root, sub); !slices.Contains(got, wt) {
		t.Fatalf("roots %v lack the checkout %s", got, wt)
	}
}

func TestCodexWorktreeWorker_ReadOnlyWins(t *testing.T) {
	root, wt := codexWorktreeProject(t)
	// A read-only worker leaves git's folder as it found it.
	logs := filepath.Join(root, ".git", "logs")
	if err := os.RemoveAll(logs); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := os.Stat(logs); err == nil {
			t.Error("a read-only choice made the git logs folder")
		}
	}()
	for _, extra := range [][]string{{"--sandbox", "read-only"}, {"-c", `sandbox_mode="read-only"`}} {
		if got := codexWorktreeRootsFor(root, wt, extra...); len(got) != 0 {
			t.Errorf("%v: roots %v", extra, got)
		}
	}
	config := filepath.Join(os.Getenv("CODEX_HOME"), "config.toml")
	if err := os.WriteFile(config, []byte("sandbox_mode = \"read-only\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := codexWorktreeRootsFor(root, wt); len(got) != 0 {
		t.Errorf("read-only config: roots %v", got)
	}
}

func TestCodexWorktreeWorker_NoGrantOtherwise(t *testing.T) {
	root, wt := codexWorktreeProject(t)
	if got := codexWorktreeRootsFor(root, root); len(got) != 0 {
		t.Errorf("main checkout: roots %v", got)
	}
	foreign := resolvedPath(t.TempDir())
	gitForCodexWT(t, foreign, "init", "-q")
	if got := codexWorktreeRootsFor(root, foreign); len(got) != 0 {
		t.Errorf("another repository: roots %v", got)
	}
	t.Setenv(hooks.DelegateRunEnv, "")
	if got := codexWorktreeRootsFor(root, wt); len(got) != 0 {
		t.Errorf("not a delegate worker: roots %v", got)
	}
}

func gitForCodexWT(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestCodexWorktreeWorker_NoGrantWhenCdLeavesTheCheckout(t *testing.T) {
	root, wt := codexWorktreeProject(t)
	for _, extra := range [][]string{
		{"-C", root}, {"-C" + root}, {"-C=" + root}, {"--cd", root}, {"--cd=" + root},
		{"-C", "../.."}, {"-C", wt, "--cd", root},
	} {
		if got := codexWorktreeRootsFor(root, wt, extra...); len(got) != 0 {
			t.Errorf("%v: roots %v", extra, got)
		}
	}
	// A folder of the checkout itself, and prompt text after --, change nothing.
	for _, extra := range [][]string{{"-C", wt}, {"--cd=."}, {"--", "-C", root}} {
		if got := codexWorktreeRootsFor(root, wt, extra...); len(got) == 0 {
			t.Errorf("%v: no roots", extra)
		}
	}
}
