// Package gitwatch reads the state of a branch's pull request (its checks,
// its basics and the work item it links to) by shelling out to the gh and
// git CLIs. It never signs in to GitHub, which gh does. Only GH can
// change something on GitHub, and only its caller decides to.
package gitwatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DefaultTimeout bounds a single gh or git call.
const DefaultTimeout = 25 * time.Second

// ErrNotAvailable marks a condition where the data cannot be read at all:
// the executable is missing or gh is not signed in. Callers report it as a
// state, not a failure.
var ErrNotAvailable = errors.New("not available")

// Runner runs one external command and returns its output. A non-zero exit
// is reported through exitCode, not err: gh exits non-zero with valid JSON
// on stdout (8 pending, 1 failed). err is for "could not run it at all".
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout, stderr []byte, exitCode int, err error)
}

// ExecRunner is the os/exec Runner. A zero Timeout means DefaultTimeout. A
// non-empty Dir runs the command there, so gh reads that folder's repository
// (status --all reads every registered project from one process).
type ExecRunner struct {
	Timeout time.Duration
	Dir     string
	Env     []string // set on top of this process's environment
}

// Run implements Runner.
func (r ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	var stdout bytes.Buffer
	stderr, code, err := r.exec(ctx, &stdout, name, args...)
	return stdout.Bytes(), stderr, code, err
}

// exec runs the command with its output going to stdout.
func (r ExecRunner) exec(ctx context.Context, stdout io.Writer, name string, args ...string) ([]byte, int, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), r.Env...)
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return stderr.Bytes(), -1, fmt.Errorf("%s: %w", name, ctx.Err())
	}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return stderr.Bytes(), 0, nil
	case errors.As(err, &exitErr):
		return stderr.Bytes(), exitErr.ExitCode(), nil
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return nil, -1, fmt.Errorf("%s not found: %w", name, ErrNotAvailable)
	default:
		return nil, -1, fmt.Errorf("run %s: %w", name, err)
	}
}

// FakeResult is one recorded outcome for FakeRunner.
type FakeResult struct {
	Stdout string
	Stderr string
	Exit   int
	Err    error
}

// FakeRunner answers from recorded results keyed by the space-joined argv
// ("gh pr view --json number"). An argv with no result is an error, so a
// test never reaches a real command. Seq, when it holds results for an
// argv, answers them in order and then repeats the last; it wins over
// Results. Calls records every argv in order.
type FakeRunner struct {
	Results map[string]FakeResult
	Seq     map[string][]FakeResult
	Calls   []string
}

// Run implements Runner.
func (f *FakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	key := strings.Join(append([]string{name}, args...), " ")
	f.Calls = append(f.Calls, key)
	res, ok := f.Results[key]
	if seq := f.Seq[key]; len(seq) > 0 {
		res, ok = seq[0], true
		if len(seq) > 1 {
			f.Seq[key] = seq[1:]
		}
	}
	if !ok {
		return nil, nil, -1, fmt.Errorf("fake runner: no result for %q", key)
	}
	return []byte(res.Stdout), []byte(res.Stderr), res.Exit, res.Err
}
