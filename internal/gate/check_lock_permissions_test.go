package gate

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func readOnlyCheckPath(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0700); err != nil {
			t.Error(err)
		}
	})
}

func TestHeavyWritableLockFolder(t *testing.T) {
	lock := heldCheck(t)
	readOnlyCheckPath(t, filepath.Dir(filepath.Dir(lock.Path())))
	w := &releaseOnWait{lock: lock}
	_, err := RunManagedGate(t.Context(), "probe", "", nil, io.Discard, w, "true")
	if err != nil || w.waits != 1 {
		t.Fatalf("waits=%d err=%v", w.waits, err)
	}
}

func TestHeavyPermissionFallback(t *testing.T) {
	for _, script := range []bool{false, true} {
		for _, kind := range []string{"directory", "file", "missing", "other"} {
			name := "gate"
			if script {
				name = "script"
			}
			t.Run(name+"/"+kind, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("WIPNOTE_CHECK_HOLDER", "")
				dir := filepath.Join(home, ".wipnote", "locks")
				path := filepath.Join(dir, "check.lock")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				switch kind {
				case "directory":
					readOnlyCheckPath(t, dir)
				case "file":
					if err := os.WriteFile(path, nil, 0400); err != nil {
						t.Fatal(err)
					}
				case "missing":
					if err := os.Remove(dir); err != nil {
						t.Fatal(err)
					}
					readOnlyCheckPath(t, filepath.Dir(dir))
				case "other":
					if err := os.Mkdir(path, 0700); err != nil {
						t.Fatal(err)
					}
				}
				out, err := checkProbe(t, script)
				if kind == "other" {
					if err == nil || !strings.Contains(strings.ToLower(out), "is a directory") || !strings.Contains(out, path) || strings.Contains(out, "started holder=") {
						t.Fatalf("missing lock error: %v %q", err, out)
					}
					return
				}
				if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, path) || !strings.Contains(out, "started holder=") {
					t.Fatalf("expected warning and command: %v %q", err, out)
				}
			})
		}
	}
}

func checkProbe(t *testing.T, script bool) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stubStreamingGo(t)
	if script {
		data, err := exec.CommandContext(ctx, "bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example").CombinedOutput()
		return string(data), err
	}
	var stderr strings.Builder
	out, err := RunManagedGate(ctx, "probe", "", nil, io.Discard, &stderr, "go")
	if err != nil {
		return stderr.String() + err.Error(), err
	}
	return stderr.String() + out, nil
}

func TestHeavySessionLockError(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".wipnote", "locks", "check.lock")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	writeProfile(t, root, map[string]string{"probe": "echo ok"}, []string{"probe"})
	_, err := RunSession(RunOptions{ProjectRoot: root, SessionID: "session-check", Source: "check", Phase: "quality", Harness: "codex", Stdout: io.Discard, Stderr: io.Discard})
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(strings.ToLower(err.Error()), "is a directory") {
		t.Fatalf("lost lock error: %v", err)
	}
}

// Intercept the first flock after current() without racing a second process.
func TestStreamingFlock(t *testing.T) {
	for _, mode := range []string{"replace", "deny"} {
		t.Run(mode, func(t *testing.T) {
			lock := heldCheck(t)
			t.Setenv(holderEnv, strconv.Itoa(os.Getpid()))
			dir := t.TempDir()
			writeNestedFile(t, dir, "CheckFlock.pm", `
use Errno qw(EACCES);
my $first = 1;
*CORE::GLOBAL::flock = sub {
    if ($first) {
        $first = 0;
        if ($ENV{TEST_FLOCK} eq "deny") {
            $! = EACCES;
            return 0;
        }
        my $path = "$ENV{HOME}/.wipnote/locks/check.lock";
        rename $path, "$path.old" or die $!;
    }
    return CORE::flock($_[0], $_[1]);
};
1;
`)
			t.Setenv("PERL5LIB", dir)
			t.Setenv("PERL5OPT", "-MCheckFlock")
			t.Setenv("TEST_FLOCK", mode)
			t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "1")
			out, err := checkProbe(t, true)
			if err != nil || strings.Contains(out, "Waiting for heavy check") || !strings.Contains(out, "started holder=") {
				t.Fatalf("script should run without waiting: %v %s", err, out)
			}
			if mode == "deny" {
				if !strings.Contains(out, "warning: running without the check lock at "+lock.Path()) {
					t.Fatalf("missing denial warning: %s", out)
				}
			} else if data, err := os.ReadFile(lock.Path()); err != nil || len(data) != 0 || strings.Contains(out, "warning:") {
				t.Fatalf("expected a fresh lock cleared on exit: %q %v %s", data, err, out)
			}
		})
	}
}
