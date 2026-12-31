package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

const holderEnv = "WIPNOTE_CHECK_HOLDER"
const waitSecondsEnv = "WIPNOTE_CHECK_WAIT_SECONDS"

var ErrCheckLock = errors.New("lock quality gate")

func checkWaitLimit() time.Duration {
	seconds, err := strconv.ParseUint(os.Getenv(waitSecondsEnv), 10, 64)
	if err != nil || seconds > math.MaxInt64/uint64(time.Second) {
		return 30 * time.Minute
	}
	return time.Duration(seconds) * time.Second
}

// CheckLockRoots prepares the narrow write grant for a sandboxed worker.
func CheckLockRoots(w io.Writer) []string {
	dir, err := ensureLockDir()
	if err != nil {
		if w != nil {
			fmt.Fprintf(w, "warning: cannot grant the check lock folder: %v\n", err)
		}
		return nil
	}
	return []string{dir}
}

func ensureLockDir() (string, error) {
	dir := filepath.Join(paths.DataDir(), "locks")
	if !filepath.IsAbs(dir) {
		return dir, errNoHome
	}
	// locks is a direct child of the application home. Never grant its target.
	if err := os.MkdirAll(dir, 0700); err != nil && !os.IsExist(err) {
		return dir, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return dir, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return dir, fmt.Errorf("%s is a symbolic link", dir)
	}
	if !info.IsDir() {
		return dir, fmt.Errorf("%s is not a directory", dir)
	}
	return dir, nil
}

func acquireCheck(ctx context.Context, w io.Writer) (string, func(), error) {
	dir, err := ensureLockDir()
	path := filepath.Join(dir, "check.lock")
	if err == nil {
		var holder string
		var release func()
		limit, start := checkWaitLimit(), time.Now()
		holder, release, err = lockCheckFile(ctx, w, path, limit)
		if waited := time.Since(start).Truncate(time.Second); waited > 0 {
			// Later commands of this check only get the time that is left.
			left := max(0, limit-waited) / time.Second
			err = errors.Join(err, os.Setenv(waitSecondsEnv, strconv.Itoa(int(left))))
		}
		if err == nil {
			return holder, release, nil
		}
	}
	unlocked := errors.Is(err, errCheckWaitLimit) || errors.Is(err, errNoHome) ||
		errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS)
	if unlocked && ctx.Err() == nil {
		fmt.Fprintf(w, "warning: running without the check lock at %s: %v\n", path, err)
		return "", func() {}, nil
	}
	return "", nil, fmt.Errorf("%w: %s: %w", ErrCheckLock, path, errors.Join(err, ctx.Err()))
}

// A waiter may have opened a file that no longer names the active lock.
func lockCheckFile(ctx context.Context, w io.Writer, path string, limit time.Duration) (string, func(), error) {
	deadline := time.Now().Add(limit)
	announced := false
	for range 3 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
		if err != nil {
			if info, statErr := os.Lstat(path); statErr == nil && !safeCheckFile(info) && !info.IsDir() {
				return "", nil, errUnsafeCheck
			}
			return "", nil, err
		}
		parent, err := waitCheck(ctx, w, f, &announced, deadline)
		if err == nil {
			err = currentCheckFile(f)
		}
		if err != nil {
			f.Close()
			if errors.Is(err, errReplacedCheck) {
				continue
			}
			return "", nil, err
		}
		if parent != "" {
			f.Close()
			return parent, func() {}, nil
		}
		return publishCheck(f, w)
	}
	return "", nil, errReplacedCheck
}

var (
	errUnsafeCheck    = errors.New("expected a regular lock file owned by this user with one link")
	errReplacedCheck  = errors.New("check lock file replaced while waiting")
	errNoHome         = errors.New("no home folder for the check lock")
	errCheckWaitLimit = errors.New("wait limit reached for heavy check")
)

func safeCheckFile(info os.FileInfo) bool {
	st := info.Sys().(*syscall.Stat_t)
	return info.Mode().IsRegular() && st.Uid == uint32(os.Geteuid()) && st.Nlink == 1
}

func currentCheckFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	name, err := os.Lstat(f.Name())
	if os.IsNotExist(err) || (err == nil && !os.SameFile(info, name)) {
		return errReplacedCheck
	}
	if err != nil {
		return err
	}
	if !safeCheckFile(info) {
		return errUnsafeCheck
	}
	return nil
}

func waitCheck(ctx context.Context, w io.Writer, f *os.File, announced *bool, deadline time.Time) (string, error) {
	if err := currentCheckFile(f); err != nil {
		return "", err
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != syscall.EWOULDBLOCK {
			return "", err
		}
		remaining := time.Until(deadline)
		if !*announced || remaining <= 0 {
			var b [256]byte
			n, err := f.ReadAt(b[:], 0)
			if err != nil && err != io.EOF {
				return "", err
			}
			name := strings.TrimSpace(string(b[:n]))
			if old := os.Getenv(holderEnv); !*announced && nestedCheck(old, name) {
				return old, nil
			}
			if name == "" {
				name = "another check is starting"
			}
			if remaining <= 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
				return "", fmt.Errorf("%w: %s", errCheckWaitLimit, name)
			}
			fmt.Fprintf(w, "Waiting for heavy check: %s\n", name)
			*announced = true
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(min(remaining, 200*time.Millisecond)):
		}
	}
}

func publishCheck(f *os.File, w io.Writer) (string, func(), error) {
	pid := strconv.Itoa(os.Getpid())
	err := f.Truncate(0)
	if err == nil {
		_, err = f.WriteString("quality check PID " + pid + "\n")
	}
	if err != nil {
		f.Close()
		return "", nil, err
	}
	return pid, func() {
		if err := f.Truncate(0); err != nil {
			fmt.Fprintf(w, "clear quality check holder: %v\n", err)
		}
		if err := f.Close(); err != nil {
			fmt.Fprintf(w, "unlock quality check: %v\n", err)
		}
	}, nil
}

func nestedCheck(marker, holder string) bool {
	pid, err := strconv.Atoi(marker)
	return err == nil && pid > 0 && pid <= 1<<31-1 &&
		strings.HasSuffix(holder, " PID "+marker) && syscall.Kill(pid, 0) == nil
}
