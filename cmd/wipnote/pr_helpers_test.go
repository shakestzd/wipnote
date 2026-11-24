package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Work item ids used across the pr tests. They are literals so the
// expectations never come from the code under test.
const (
	prItemA = "feat-aaaaaaaa"
	prItemB = "feat-bbbbbbbb"
	prItemC = "bug-cccccccc"
)

// prTestRepo is a real git repo in t.TempDir() with a "main" base commit and
// a "feature" branch checked out.
type prTestRepo struct {
	t     *testing.T
	dir   string
	clock int
}

func newPRTestRepo(t *testing.T) *prTestRepo {
	t.Helper()
	r := &prTestRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.git("config", "commit.gpgsign", "false")
	r.commit("base commit", map[string]string{"README.md": "base\n"})
	r.git("checkout", "-q", "-b", "feature")
	return r
}

// git runs a git command in the repo and fails the test on error.
func (r *prTestRepo) git(args ...string) string {
	r.t.Helper()
	out, err := r.tryGit(args...)
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(out)
}

func (r *prTestRepo) tryGit(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// write puts files in the work tree without committing them.
func (r *prTestRepo) write(files map[string]string) {
	r.t.Helper()
	for name, body := range files {
		p := filepath.Join(r.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

// commit writes files and commits them with message. Each commit gets its
// own author date, one minute after the last, and returns its full sha.
func (r *prTestRepo) commit(message string, files map[string]string) string {
	r.t.Helper()
	r.write(files)
	r.git("add", "-A")
	r.clock++
	date := fmt.Sprintf("2026-01-01T10:%02d:00Z", r.clock)
	r.git("commit", "-q", "--date", date, "-m", message)
	return r.git("rev-parse", "HEAD")
}

func (r *prTestRepo) head() string     { return r.git("rev-parse", "HEAD") }
func (r *prTestRepo) headTree() string { return r.git("rev-parse", "HEAD^{tree}") }

// subjects lists the subjects of main..HEAD, oldest first.
func (r *prTestRepo) subjects() []string {
	out := r.git("log", "--reverse", "--format=%s", "main..HEAD")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// fakePRStore answers work item facts from a map.
type fakePRStore map[string]prItemFacts

func (f fakePRStore) Item(id string) prItemFacts { return f[id] }

func hasProblem(a *prAudit, kind string) bool {
	for _, p := range a.Problems {
		if p.Kind == kind {
			return true
		}
	}
	return false
}

func problemFix(a *prAudit, kind string) string {
	for _, p := range a.Problems {
		if p.Kind == kind {
			return p.Fix
		}
	}
	return ""
}
