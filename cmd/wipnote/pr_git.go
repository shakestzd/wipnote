package main

// Git access for the `wipnote pr` commands (feat-a2deb179). Every call runs
// with `git -C <repo>`, so the commands work on any repo directory and the
// tests can build their own. The user's hooks, editor and signing settings
// are switched off so a rewrite never stops for a prompt or a hook.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// prGitEnvDrop lists variables that would point git at another repo or index.
var prGitEnvDrop = map[string]bool{
	"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true,
	"GIT_OBJECT_DIRECTORY": true, "GIT_COMMON_DIR": true,
}

// prGitEnv is the environment for every git call: no editor, no terminal
// prompt, no repo override from the caller.
func prGitEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !prGitEnvDrop[name] {
			env = append(env, kv)
		}
	}
	env = append(env, "GIT_EDITOR=true", "GIT_TERMINAL_PROMPT=0")
	return append(env, extra...)
}

// prGit runs git in dir and returns trimmed stdout.
func prGit(dir string, args ...string) (string, error) {
	return prGitEnvRun(dir, nil, args...)
}

// prGitEnvRun runs git in dir with extra environment entries.
func prGitEnvRun(dir string, extra []string, args ...string) (string, error) {
	full := append([]string{
		"-C", dir,
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "commit.gpgsign=false",
		"-c", "core.quotepath=false",
	}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = prGitEnv(extra...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("git %s: %s", prGitVerb(args), msg)
	}
	return strings.TrimRight(stdout.String(), "\n"), nil
}

// prGitVerb is the git subcommand in args, past any "-c key=value" pairs.
func prGitVerb(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		return args[i]
	}
	return ""
}

// prRepoRoot is the top of the git work tree that holds dir.
func prRepoRoot(dir string) (string, error) {
	return prGit(dir, "rev-parse", "--show-toplevel")
}

// resolvePRBase picks the base branch. An explicit base wins. Otherwise it is
// the branch origin/HEAD names, then main, master, origin/main, origin/master,
// as `wipnote review` tries them, and "main" when none exists.
func resolvePRBase(dir, base string) string {
	if base != "" {
		return base
	}
	var candidates []string
	if ref, err := prGit(dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		name := strings.TrimPrefix(ref, "origin/")
		candidates = append(candidates, name, ref)
	}
	candidates = append(candidates, "main", "master", "origin/main", "origin/master")
	for _, c := range candidates {
		if _, err := prGit(dir, "rev-parse", "--verify", "--quiet", c+"^{commit}"); err == nil {
			return c
		}
	}
	return "main"
}

// prMergeBase is merge-base(base, HEAD).
func prMergeBase(dir, base string) (string, error) {
	mb, err := prGit(dir, "merge-base", base, "HEAD")
	if err != nil {
		return "", fmt.Errorf("no merge base between %s and HEAD: %w", base, err)
	}
	return mb, nil
}

// prDirtyEntries lists uncommitted and untracked paths, one status line each.
func prDirtyEntries(dir string) ([]string, error) {
	out, err := prGit(dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// prRefuseDirty returns an error when the work tree has uncommitted or
// untracked changes. what names the action that cannot go ahead.
func prRefuseDirty(dir, what string) error {
	dirty, err := prDirtyEntries(dir)
	if err != nil {
		return err
	}
	if len(dirty) > 0 {
		return fmt.Errorf("%s: the work tree has uncommitted or untracked changes (%d paths); commit them first", what, len(dirty))
	}
	return nil
}

// prGitPathExists reports whether a path under the git dir exists, such as
// rebase-merge while a rebase is in progress.
func prGitPathExists(dir, name string) bool {
	p, err := prGit(dir, "rev-parse", "--git-path", name)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	_, err = os.Stat(p)
	return err == nil
}

// prReadGitPath reads a file under the git dir, or "" when it is absent.
func prReadGitPath(dir, name string) string {
	p, err := prGit(dir, "rev-parse", "--git-path", name)
	if err != nil {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}
