package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Git calls and checks the store move makes in a project's own repository
// (feat-b153fe64). They found their way here from the review of PR 390: a
// launch must not wait on the project's git for ever, and it must not act on
// a store location it cannot trust.

// storeMoveGitLimit bounds one git call in the project. A signing prompt or a
// stalled disk otherwise holds a launch for as long as git waits.
var storeMoveGitLimit = 60 * time.Second

func storeMoveGitCmd(dir string, args ...string) (*exec.Cmd, func() bool) {
	ctx, cancel := context.WithTimeout(context.Background(), storeMoveGitLimit)
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	// SIGTERM lets git remove its index.lock. A kill would leave the lock and
	// block the user's next git command.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	// The returned func frees the timer and reports a call that ran out of time.
	return cmd, func() bool {
		late := ctx.Err() == context.DeadlineExceeded
		cancel()
		return late
	}
}

// storeMoveGit runs one bounded git command in dir and returns its combined
// output. A call that ran out of time says so in its error.
func storeMoveGit(dir string, args ...string) ([]byte, error) {
	cmd, done := storeMoveGitCmd(dir, args...)
	out, err := cmd.CombinedOutput()
	if late := done(); late && err != nil {
		return out, fmt.Errorf("git %s did not finish within %s", args[0], storeMoveGitLimit)
	}
	return out, err
}

// storeMoveGitBatch is runGitMutationBatch with every call bounded.
func storeMoveGitBatch(top string, cmds ...[]string) ([]byte, error) {
	return withGitMutationLock(top, func() ([]byte, error) {
		var out []byte
		var err error
		for _, args := range cmds {
			if out, err = runGitWithLockRetryVia(storeMoveGit, top, args...); err != nil {
				return out, err
			}
		}
		return out, err
	})
}

// storeMoveCommonDir is gitCommonDir with the call bounded.
func storeMoveCommonDir(dir string) (string, error) {
	cmd, done := storeMoveGitCmd(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	out, err := cmd.Output()
	done()
	if err != nil {
		return "", fmt.Errorf("git -C %s rev-parse --git-common-dir: %w", dir, err)
	}
	raw := filepath.Clean(strings.TrimSpace(string(out)))
	if resolved, evalErr := filepath.EvalSymlinks(raw); evalErr == nil {
		return resolved, nil
	}
	return raw, nil
}

// storeMoveCheckouts lists every checkout of the repo at code: the main one
// and each linked worktree. It is only code when git cannot say.
func storeMoveCheckouts(code string) []string {
	out, err := storeMoveGit(code, "worktree", "list", "--porcelain")
	if err != nil {
		return []string{code}
	}
	var tops []string
	for _, line := range strings.Split(string(out), "\n") {
		if top, ok := strings.CutPrefix(line, "worktree "); ok && top != "" {
			tops = append(tops, top)
		}
	}
	if len(tops) == 0 {
		return []string{code}
	}
	return tops
}

// unsafeStoreMove says why the plan must not run, or "". The move deletes the
// folder the plan names, so the plan must name a store folder in the project.
func unsafeStoreMove(p storeMovePlan) string {
	// project.json is a plain file. A moved_from of "../x" once made a launch
	// copy files out of a folder beside the project and delete it.
	if p.owner != "" && (!filepath.IsLocal(p.rel) || filepath.Base(p.rel) != ".wipnote") {
		return fmt.Sprintf("%s names %q as the old store folder, which is no .wipnote folder inside the project; wipnote changed nothing. Correct moved_from in that file", filepath.Join(p.owner, "project.json"), filepath.ToSlash(p.rel))
	}
	// A plain file named .wipnote once moved as a store with one record.
	if p.src != "" && !isDirPath(p.src) {
		return p.src + " is not a folder, so it holds no store to move"
	}
	return ""
}

// sparseSkipReason starts the reason for a checkout whose sparse checkout
// leaves the store out. `git rm` refuses such paths, so the untrack failed
// with the same error on every launch.
const sparseSkipReason = "its sparse checkout leaves the store folder out"

// checkoutSkipReason says why a run leaves the store at rel in the checkout at
// top alone for now, or "".
func checkoutSkipReason(top, rel string) string {
	if reason := checkoutBusy(top); reason != "" {
		return reason
	}
	out, err := storeMoveGit(top, "ls-files", "-t", "-z", "--", rel)
	if err != nil {
		return ""
	}
	for _, entry := range strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }) {
		if strings.HasPrefix(entry, "S ") {
			return sparseSkipReason + " (add it with `git sparse-checkout add " + filepath.ToSlash(rel) + "`)"
		}
	}
	return ""
}

// excludeStoreFolder keeps a stray .wipnote/ out of the repo's `git status`. A
// wipnote process started before the move can put runtime files back there.
// The rule goes in the repo's own info/exclude, which git never commits.
func excludeStoreFolder(top, rel string) {
	line := "/" + filepath.ToSlash(rel) + "/"
	commonDir, err := storeMoveCommonDir(top)
	if err != nil {
		return
	}
	path := filepath.Join(commonDir, "info", "exclude")
	existing, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(l) == line {
			return
		}
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString("\n" + line + "\n")
}
