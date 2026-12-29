package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// workIn runs a program with dir as its working directory until the test ends.
func workIn(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no check on this system")
	}
	cmd := exec.Command("sleep", "60")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
}

// runFrom runs a copy of sleep that lies in dir, with another working
// directory, until the test ends.
func runFrom(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("macOS does not run a copy of a system program")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(sleep)
	if err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(dir, "sleep")
	if err := os.WriteFile(cp, program, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(cp, "60")
	cmd.Dir = t.TempDir()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
}

// A program that is still at work in the worktree can write after every other
// check, so it keeps the worktree.
func TestClean_KeepsAWorktreeThatAProgramHasOpen(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no check on this system")
	}
	for name, use := range map[string]func(t *testing.T, path string){
		"an open file": func(t *testing.T, path string) {
			f, err := os.OpenFile(filepath.Join(path, "build", "notes.txt"), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = f.Close() })
		},
		"a working directory": func(t *testing.T, path string) {
			workIn(t, filepath.Join(path, "build"))
		},
		"a running program's own file": func(t *testing.T, path string) {
			runFrom(t, filepath.Join(path, "build"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, path := ignoringWorktree(t, "build/notes.txt")
			use(t, path)
			e := cleanInto(t, repo, path, t.TempDir())
			if e.Action != "" || !strings.Contains(e.Reason, "a program still has it") {
				t.Errorf("entry = %+v, want kept for the program", e)
			}
			if _, err := os.Stat(filepath.Join(path, "build", "notes.txt")); err != nil {
				t.Errorf("file lost: %v", err)
			}
		})
	}
}

// Stop closes a worker's shell just before the worktree goes.
func TestClean_WaitsForAProgramThatIsEnding(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/notes.txt")
	cmd := exec.Command("sleep", "0.3")
	cmd.Dir = path
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	if e := cleanInto(t, repo, path, t.TempDir()); e.Action != "removed" {
		t.Errorf("entry = %+v, want removed", e)
	}
}

// Once git removes the files the archive is the only copy of them.
func TestClean_WritesAnArchiveAgainThatGoesDuringTheRemoval(t *testing.T) {
	for name, damage := range map[string]func(archive string) error{
		"deleted":             os.Remove,
		"deleted with folder": func(archive string) error { return os.RemoveAll(filepath.Dir(archive)) },
		"replaced": func(archive string) error {
			if err := os.Remove(archive); err != nil {
				return err
			}
			return os.WriteFile(archive, []byte("theirs"), 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, path := ignoringWorktree(t, "build/notes.txt")
			store := t.TempDir()
			duringRemoval = func() {
				found, _ := filepath.Glob(filepath.Join(store, "archive", "worktrees", "*.tar.gz"))
				if len(found) != 1 {
					t.Fatalf("archives = %v, want one", found)
				}
				if err := damage(found[0]); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { duringRemoval = func() {} })
			e := cleanInto(t, repo, path, store)
			if !strings.HasPrefix(e.Action, "removed") || strings.Contains(e.Action, "archive") {
				t.Fatalf("entry = %+v, want removed", e)
			}
			if got := tarBodies(t, e.Archive)["build/notes.txt"]; got != "body of build/notes.txt" {
				t.Errorf("archive %s holds %q", e.Archive, got)
			}
		})
	}
}
