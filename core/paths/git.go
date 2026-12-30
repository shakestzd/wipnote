package paths

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// errNoGitDir is returned when a git helper is called without a directory.
// The helpers never fall back to the process cwd: pass "." to mean it.
var errNoGitDir = errors.New("git: no directory given")

// GitTopLevel returns the top-level directory of the worktree that owns dir
// (`git -C dir rev-parse --show-toplevel`), independent of the process cwd.
func GitTopLevel(dir string) (string, error) {
	if dir == "" {
		return "", errNoGitDir
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("git -C %s rev-parse --show-toplevel: %w", dir, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// GitHead returns the full sha of HEAD in dir, or "" when it cannot be
// resolved (no repository, no commits, or no dir given).
func GitHead(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// gitLocationVars point git at another repo than that of the folder it runs in.
// A git hook sets them for its own repo.
var gitLocationVars = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR"}

// ClearGitLocation removes those variables from this process, for a command
// whose every git call names the folder it means.
func ClearGitLocation() {
	for _, name := range gitLocationVars {
		os.Unsetenv(name) //nolint:errcheck // fails only for an invalid name
	}
}

// GitEnv is this process's environment without those variables, for a git
// command that names the folder it means.
func GitEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(gitLocationVars, name) {
			env = append(env, kv)
		}
	}
	return env
}

// gitOutput runs git in dir, with the variables that would redirect it to
// another repo removed (a git hook sets them for its own repo).
func gitOutput(dir string, args ...string) (string, error) {
	return gitOutputWithin(gitProbeTimeout, dir, args...)
}

// gitConfig is what the config of gitDir has for the key that args end with, or ""
// without an error where it has none: git exits with 1 then.
func gitConfig(dir, gitDir string, args ...string) (string, error) {
	out, err := gitOutput(dir, append([]string{"--git-dir=" + gitDir, "config"}, args...)...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return out, err
}

// gitOutputWithin is gitOutput with its own time limit, for git commands that
// write a whole store and so take longer than a probe.
func gitOutputWithin(limit time.Duration, dir string, args ...string) (string, error) {
	cmd, cancel := boundedGitWithin(limit, dir, args...)
	defer cancel()
	cmd.Env = append(GitEnv(), "LC_ALL=C") // outsideWorkTree reads the message
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// outsideWorkTree reports that git ran and said that dir is in no work tree, or
// that there is no dir. Every other error leaves open where dir belongs.
func outsideWorkTree(dir string, err error) bool {
	if _, statErr := os.Stat(dir); errors.Is(statErr, fs.ErrNotExist) {
		return true
	}
	said := gitMessage(err)
	return strings.Contains(said, "not a git repository (or any") || strings.Contains(said, "must be run in a work tree")
}

// gitMessage is what git wrote about its error, or the error itself.
func gitMessage(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return strings.TrimSpace(string(exit.Stderr))
	}
	return err.Error()
}

// gitProbeTimeout bounds a git probe. Resolution runs in every hook, and a
// directory on a stalled mount (autofs at /home on macOS, a dead network share)
// otherwise blocks git, and the hook, for as long as the mount does.
const gitProbeTimeout = 5 * time.Second

func boundedGit(dir string, args ...string) (*exec.Cmd, context.CancelFunc) {
	return boundedGitWithin(gitProbeTimeout, dir, args...)
}

func boundedGitWithin(limit time.Duration, dir string, args ...string) (*exec.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.WaitDelay = time.Second // a git stuck in the kernel cannot hold us past the kill
	return cmd, cancel
}
