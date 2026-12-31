package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
)

// codexWorktreeProject is a project with a store and a linked worktree, seen
// by a delegate worker with an empty Codex home.
func codexWorktreeProject(t *testing.T) (root, wt string) {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("HOME", resolvedPath(t.TempDir()))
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
	home := os.Getenv("HOME")
	locks := filepath.Join(home, ".wipnote", "locks")
	git := filepath.Join(root, ".git")
	want := []string{filepath.Join(root, ".wipnote"), filepath.Join(git, "objects"), filepath.Join(git, "refs"),
		filepath.Join(git, "logs"), filepath.Join(git, "worktrees", "w1"), locks}
	opts := codexLaunchOpts{ProjectRoot: wt, WorktreeRoot: wt, WipnoteRoot: root, ExtraArgs: []string{"--sandbox", "workspace-write"}}
	applyCodexHostFlags("codex", &opts)
	if info, err := os.Stat(locks); err != nil || !info.IsDir() {
		t.Errorf("missing lock folder before launch: %v", err)
	}
	if _, got := cutCodexAddDirs(buildCodexArgs(opts, 0, nil)); !slices.Equal(got, want) {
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
	inherited := os.Getenv("HOME")
	root, wt := codexWorktreeProject(t)
	if home := os.Getenv("HOME"); home == "" || home == inherited {
		t.Fatal("codexWorktreeProject reused the inherited home")
	}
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

func TestCodexWorktreeWorker_InPlace(t *testing.T) {
	root, _ := codexWorktreeProject(t)
	home := os.Getenv("HOME")
	locks := filepath.Join(home, ".wipnote", "locks")
	for _, mode := range []string{"read-only", "workspace-write"} {
		opts := codexLaunchOpts{ProjectRoot: root, WorktreeRoot: root, WipnoteRoot: root, ExtraArgs: []string{"--sandbox", mode}}
		applyCodexHostFlags("codex", &opts)
		_, got := cutCodexAddDirs(buildCodexArgs(opts, 0, nil))
		info, err := os.Stat(locks)
		if mode == "read-only" {
			if len(got) != 0 || !os.IsNotExist(err) {
				t.Errorf("read-only roots %v, stat %v", got, err)
			}
		} else if !slices.Equal(got, []string{locks}) || err != nil || !info.IsDir() {
			t.Errorf("in-place roots %v, want only %s, stat %v", got, locks, err)
		}
	}
}

func TestCodexWorktreeWorker_LockCannotChooseSandbox(t *testing.T) {
	root, _ := codexWorktreeProject(t)
	for _, tc := range []struct {
		name, help string
		args       []string
		grant      bool
	}{
		{"older", "--add-dir", nil, false},
		{"unknown", "--add-dir", []string{"-c", "default_permissions=custom"}, false},
		{"preset", "--approve-for-me", nil, true},
		{"override", "--add-dir", []string{"-c", "sandbox_mode=workspace-write"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := resolvedPath(t.TempDir())
			t.Setenv("HOME", home)
			codexHelpFn = func(string) (string, error) { return tc.help, nil }
			opts := codexLaunchOpts{ProjectRoot: root, WorktreeRoot: root, WipnoteRoot: root, ExtraArgs: tc.args}
			applyCodexHostFlags("codex", &opts)
			lock := filepath.Join(home, ".wipnote", "locks")
			_, err := os.Stat(lock)
			if opts.SandboxMode != "" || slices.Contains(opts.WritableRoots, lock) != tc.grant || os.IsNotExist(err) == tc.grant {
				t.Errorf("mode=%q roots=%v stat=%v", opts.SandboxMode, opts.WritableRoots, err)
			}
		})
	}
}

func TestCodexWorktreeWorker_LinkedLockFolder(t *testing.T) {
	root, wt := codexWorktreeProject(t)
	home := os.Getenv("HOME")
	dir := filepath.Join(home, ".wipnote")
	target := resolvedPath(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "locks")
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	opts := codexLaunchOpts{ProjectRoot: wt, WorktreeRoot: wt, WipnoteRoot: root, ExtraArgs: []string{"--sandbox", "workspace-write"}}
	warning := captureStderr(t, func() { applyCodexHostFlags("codex", &opts) })
	_, dirs := cutCodexAddDirs(buildCodexArgs(opts, 0, nil))
	for _, d := range dirs {
		if resolvedPath(d) == target {
			t.Errorf("granted linked lock folder %s", d)
		}
	}
	if !slices.Contains(dirs, filepath.Join(root, ".wipnote")) || !strings.Contains(warning, lock) || !strings.Contains(warning, "symbolic link") {
		t.Errorf("roots %v warning %q", dirs, warning)
	}
}

func TestCodexWorktreeWorker_ProjectLockTrust(t *testing.T) {
	root, _ := codexWorktreeProject(t)
	writeFiles(t, root, map[string]string{".codex/config.toml": "sandbox_mode = \"workspace-write\"\n"})
	codexHelpFn = func(string) (string, error) { return "--approve-for-me", nil }
	for _, level := range []string{"untrusted", "", "trusted"} {
		t.Run(level, func(t *testing.T) {
			home := resolvedPath(t.TempDir())
			t.Setenv("HOME", home)
			config := ""
			if level != "" {
				config = "[projects.\"" + root + "\"]\ntrust_level = \"" + level + "\"\n"
			}
			isolateCodexHome(t, map[string]string{"config.toml": config})
			t.Setenv(hooks.DelegateRunEnv, "dlg-0123456789ab")
			opts := codexLaunchOpts{ProjectRoot: root, WorktreeRoot: root, WipnoteRoot: root}
			applyCodexHostFlags("codex", &opts)
			args := buildCodexArgs(opts, 0, nil)
			_, dirs := cutCodexAddDirs(args)
			if slices.Contains(dirs, filepath.Join(home, ".wipnote", "locks")) != (level == "trusted") || slices.Contains(args, "--approve-for-me") || slices.Contains(args, "--sandbox") {
				t.Fatalf("trust %q roots %v preset %v sandbox %q", level, dirs, opts.ExtraArgs, opts.SandboxMode)
			}
		})
	}
}

func TestCodexSandboxChoice_PresetsAllowWriting(t *testing.T) {
	for _, flag := range []string{"--approve-for-me", "--not-so-yolo", "--full-auto"} {
		if got := readCodexSandboxChoice(codexLaunchOpts{ExtraArgs: []string{flag}}); !got.WorkspaceWrite || got.Source != flag {
			t.Errorf("%s: %+v", flag, got)
		}
	}
}
