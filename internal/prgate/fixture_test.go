package prgate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
)

// fixture is a clone on the branch topic with a bare origin.
type fixture struct {
	t   *testing.T
	dir string
}

func newFixture(t *testing.T, store bool) fixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(base, "home"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.test")
	}
	f := fixture{t: t, dir: filepath.Join(base, "widgets")}
	origin := filepath.Join(base, "acme", "widgets.git")
	for _, args := range [][]string{{"init", "-q", "--bare", "-b", "main", origin}, {"init", "-q", "-b", "main", f.dir}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	f.git("remote", "add", "origin", origin)
	f.commit("base", "base.go", "package a\n")
	f.git("push", "-q", "origin", "main")
	f.git("switch", "-q", "-c", "topic")
	if store {
		_, _, err = paths.CreateExternalStore(f.dir, paths.OriginInit, func(string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f fixture) git(args ...string) string {
	f.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", f.dir}, args...)...).CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f fixture) write(name, text string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.git("add", name)
}

// commit commits one file.
func (f fixture) commit(message, name, text string) {
	f.t.Helper()
	f.write(name, text)
	f.git("commit", "-q", "-m", message)
}

// state puts a line into AGENTS.md on origin's main, under topic.
func (f fixture) state(line string) {
	f.t.Helper()
	f.git("switch", "-q", "main")
	f.commit("rules", "AGENTS.md", line+"\n")
	f.git("push", "-q", "origin", "main")
	f.git("switch", "-q", "-C", "topic")
}

func (f fixture) settings(text string) {
	f.t.Helper()
	file := paths.UserConfigPath()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) judge(call hooks.PRCall) hooks.PRVerdict {
	f.t.Helper()
	if call.Dir == "" {
		call.Dir = f.dir
	}
	return Judge(context.Background(), call)
}

func (f fixture) judgeCommit(message string) hooks.PRVerdict {
	f.t.Helper()
	return f.judge(hooks.PRCall{Action: hooks.PRActionCommit, Commit: hooks.PRCommit{Message: &message}})
}

func (f fixture) judgeTake(take hooks.PRCommit) hooks.PRVerdict {
	f.t.Helper()
	return f.judge(hooks.PRCall{Action: hooks.PRActionCommit, Commit: take})
}

// refused fails unless the verdict refuses and names each word.
func refused(t *testing.T, v hooks.PRVerdict, words ...string) {
	t.Helper()
	if v.Refuse == "" {
		t.Fatalf("verdict %+v, want a refusal", v)
	}
	for _, w := range words {
		if !strings.Contains(v.Refuse, w) {
			t.Errorf("refusal does not name %q:\n%s", w, v.Refuse)
		}
	}
}

// passed fails unless the verdict is silent.
func passed(t *testing.T, v hooks.PRVerdict) {
	t.Helper()
	if v != (hooks.PRVerdict{}) {
		t.Fatalf("verdict %+v, want none", v)
	}
}
