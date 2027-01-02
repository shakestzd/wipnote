package cloud

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

// gitTimeout bounds one git call. slowGitTimeout bounds a fetch and the checkout of
// a clone: git keeps nothing of a fetch that is cut off, so a short limit would cut
// every later one too.
var (
	gitTimeout     = 30 * time.Second
	slowGitTimeout = 10 * time.Minute
)

// allBranches is the refspec of every branch on origin.
const allBranches = "+refs/heads/*:refs/remotes/origin/*"

// git runs one git command in dir and returns its output. It runs no hooks and
// asks for no password. The error holds git's own message.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitWithin(ctx, gitTimeout, dir, args...)
}

func gitWithin(ctx context.Context, limit time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Env = append(paths.GitEnv(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %w: %s", args[0], dir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// fetch gets refspecs or commits from origin. Ctrl-C and the end of ctx stop it.
func fetch(ctx context.Context, dir string, refspecs ...string) error {
	_, err := gitWithin(ctx, slowGitTimeout, dir, append([]string{"fetch", "-q", "--no-tags", "origin"}, refspecs...)...)
	return err
}

// gitSays runs a git command that answers with its exit status: 0 is yes and
// no is the given status. Any other end is an error.
func gitSays(ctx context.Context, dir string, no int, args ...string) (bool, error) {
	_, err := git(ctx, dir, args...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == no {
		return false, nil
	}
	return err == nil, err
}

func CurrentBranch(ctx context.Context, dir string) (string, error) {
	return git(ctx, dir, "symbolic-ref", "--short", "HEAD")
}

func CheckoutRoot(ctx context.Context) (string, error) {
	return git(ctx, ".", "rev-parse", "--show-toplevel")
}
