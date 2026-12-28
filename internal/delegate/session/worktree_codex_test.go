package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

func (e *env) codexOpts(name string) SpawnOptions {
	o := e.wtOpts(name)
	o.Harness, o.Profile = HarnessCodex, ""
	return o
}

func TestSpawnWorktree_CodexRunsInItsOwnCheckout(t *testing.T) {
	e, _ := gitEnv(t)
	s, err := Spawn(context.Background(), e.deps, e.codexOpts("w1"))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := ReadInfo(e.runFolder(s.Run))
	if s.Worktree != e.wtPath("w1") || info.WorkDir != s.Worktree || info.Cwd != s.Worktree || info.ProjectDir != e.dir {
		t.Fatalf("spawned %+v info %+v", s, info)
	}
	for _, resume := range []string{"", "sid-1"} {
		info.ResumeSession = resume
		if args := strings.Join(BootArgv("wipnote", info, ""), " "); !strings.Contains(args, "--worktree "+s.Worktree) {
			t.Fatalf("resume %q: argv %s", resume, args)
		}
	}
}

func TestSpawn_CodexFromALinkedWorktreeRunsThere(t *testing.T) {
	e, _ := gitEnv(t)
	linked := filepath.Join(t.TempDir(), "linked")
	gitIn(t, e.dir, "worktree", "add", "-q", linked, "-b", "side")
	sub := filepath.Join(e.dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ cwd, want string }{
		"w1": {linked, linked},
		"w2": {sub, ""}, // a folder of the main checkout stays at the root, as before
	} {
		o := e.opts(name)
		o.Harness, o.Profile, o.Root, o.Cwd = HarnessCodex, "", e.dir, c.cwd
		s, err := Spawn(context.Background(), e.deps, o)
		if err != nil {
			t.Fatal(err)
		}
		if info, _ := ReadInfo(e.runFolder(s.Run)); info.WorkDir != c.want {
			t.Fatalf("%s: WorkDir %q, want %q", name, info.WorkDir, c.want)
		}
	}
}

func TestStopWorktree_CodexRemovesCleanKeepsDirty(t *testing.T) {
	e, _ := gitEnv(t)
	e.herdr.exitOnEnter = true
	for _, n := range []string{"w1", "w2"} {
		s, err := Spawn(context.Background(), e.deps, e.codexOpts(n))
		if err != nil {
			t.Fatal(err)
		}
		e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: "codex"})
		e.herdr.pane(PaneOf(s)).styled = "> \n"
	}
	e.setAlive(4242, "")
	_ = os.WriteFile(filepath.Join(e.wtPath("w2"), "new.txt"), []byte("x"), 0o644)
	if res := stop(t, e, "w1"); res.Kept || !res.WorktreeRemoved {
		t.Fatalf("clean stop %+v", res)
	}
	if res := stop(t, e, "w2"); !res.Kept {
		t.Fatalf("dirty stop %+v", res)
	}
	if _, err := os.Stat(e.wtPath("w2")); err != nil {
		t.Fatal("changed worktree removed")
	}
}

func TestSpawnWorktree_CodexRefusesCd(t *testing.T) {
	e, _ := gitEnv(t)
	for _, extra := range [][]string{{"-C", "/tmp"}, {"-C/tmp"}, {"-C=/tmp"}, {"--cd", "/tmp"}, {"--cd=/tmp"}} {
		o := e.codexOpts("w1")
		o.Extra = extra
		if _, err := Spawn(context.Background(), e.deps, o); !errors.Is(err, ErrBadWorktree) || !strings.Contains(err.Error(), "--cd") {
			t.Errorf("%v: %v", extra, err)
		}
	}
	if rows, _ := e.deps.Ledger.ReadAll(); len(rows) != 0 || len(e.herdr.Calls()) != 0 {
		t.Fatal("a refused spawn made something")
	}
}

// A resume of a worktree worker carries no --worktree flag, only its checkout.
func TestCheckWorktree_CodexResumeRefusesCd(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex, Root: "/p", Extra: []string{"-C", "/tmp"}, wt: wtInfo{Path: "/p/w"}}
	if err := checkWorktree(o); !errors.Is(err, ErrBadWorktree) {
		t.Fatalf("err %v", err)
	}
}
