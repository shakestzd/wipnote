package gate

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

func TestHeavyRejectLinks(t *testing.T) {
	for _, runner := range []string{"gate", "script"} {
		for kind, link := range map[string]func(string, string) error{"symlink": os.Symlink, "hardlink": os.Link} {
			t.Run(runner+"/"+kind, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				dir := filepath.Join(home, ".wipnote", "locks")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				target, path := filepath.Join(home, "original"), filepath.Join(dir, "check.lock")
				if err := os.WriteFile(target, []byte("keep me"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := link(target, path); err != nil {
					t.Fatal(err)
				}
				out, err := checkProbe(t, runner == "script")
				got, readErr := os.ReadFile(target)
				if err == nil || !strings.Contains(out, path) || strings.Contains(out, "started holder=") || readErr != nil || string(got) != "keep me" {
					t.Errorf("target=%q err=%v output=%q", got, err, out)
				}
			})
		}
	}
}

func TestHeavyHolderText(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, release, err := acquireCheck(t.Context(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".wipnote", "locks", "check.lock")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "quality check PID "+strconv.Itoa(os.Getpid())+"\n" {
		t.Errorf("Go holder %q", got)
	}
	release()
	if out, err := checkProbe(t, true); err != nil {
		t.Fatal(err, out)
	}
	if got, err := os.ReadFile(path); err != nil || len(got) != 0 {
		t.Errorf("script left %q", got)
	}
}

// waitingCheck starts a check and returns once it waits for the lock.
func waitingCheck(t *testing.T, script bool) <-chan error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	t.Cleanup(cancel)
	r, w := io.Pipe()
	t.Cleanup(func() { r.Close() })
	done := make(chan error, 1)
	go func() {
		defer w.Close()
		if script {
			cmd := exec.CommandContext(ctx, "bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example")
			cmd.Stderr = w
			done <- cmd.Run()
			return
		}
		_, release, err := acquireCheck(ctx, w)
		if err == nil {
			release()
		}
		done <- err
	}()
	scan := bufio.NewScanner(r)
	if !scan.Scan() || !strings.Contains(scan.Text(), "Waiting for heavy check") {
		t.Fatal("missing wait")
	}
	go io.Copy(io.Discard, r)
	return done
}

func TestHeavyReplacement(t *testing.T) {
	for _, runner := range []string{"gate", "script"} {
		t.Run(runner, func(t *testing.T) {
			first := heldCheck(t)
			stubStreamingGo(t)
			done := waitingCheck(t, runner == "script")
			next := flock.New(first.Path() + ".new")
			if err := next.Lock(); err != nil {
				t.Fatal(err)
			}
			defer next.Unlock()
			if err := os.Rename(next.Path(), first.Path()); err != nil {
				t.Fatal(err)
			}
			if err := first.Unlock(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				t.Fatalf("passed replacement holder: %v", err)
			case <-time.After(500 * time.Millisecond):
			}
			if err := next.Unlock(); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHeavyReleaseUsesOriginalFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, release, err := acquireCheck(t.Context(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".wipnote", "locks", "check.lock")
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new holder"), 0600); err != nil {
		t.Fatal(err)
	}
	release()
	for name, want := range map[string]string{path: "new holder", path + ".old": ""} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("got %q want %q: %v", got, want, err)
		}
	}
}

func TestHeavyRejectLinkedFolder(t *testing.T) {
	for _, script := range []bool{false, true} {
		t.Run(map[bool]string{false: "go", true: "script"}[script], func(t *testing.T) {
			home, target := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			data := filepath.Join(home, ".wipnote")
			kept := filepath.Join(target, "check.lock")
			if err := os.WriteFile(kept, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(data, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(data, "locks")); err != nil {
				t.Fatal(err)
			}
			out, err := checkProbe(t, script)
			if err == nil || !strings.Contains(out+err.Error(), "symbolic link") {
				t.Errorf("linked folder accepted: %v %q", err, out)
			}
			if got, _ := os.ReadFile(kept); string(got) != "keep" {
				t.Errorf("wrote through the link: %q", got)
			}
		})
	}
}
