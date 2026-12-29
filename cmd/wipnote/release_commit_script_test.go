package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Script tests for the release commit step of scripts/deploy-all.sh. Each runs
// the sourced function in a temporary repo with no remote, so nothing is pushed.

const releaseCommitScript = "../../scripts/release-commit.sh"

// releaseRepo is a temporary repo holding one version file and one port tree.
type releaseRepo struct {
	t   *testing.T
	dir string
}

func newReleaseRepo(t *testing.T) releaseRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	r := releaseRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q")
	r.git("config", "user.name", "Test")
	r.git("config", "user.email", "test@example.com")
	r.git("config", "commit.gpgsign", "false")
	r.git("config", "tag.gpgsign", "false")
	r.git("config", "core.hooksPath", ".git/hooks")
	r.write("version.json", "1\n")
	r.write("port/old.md", "old\n")
	r.write("other.txt", "1\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "base")
	return r
}

func (r releaseRepo) write(name, body string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r releaseRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// release commits version.json and port/ and tags only if that succeeds, in the
// order deploy-all.sh does. Like deploy-all.sh it passes one absolute path
// (version.json) and one relative path (port).
func (r releaseRepo) release() (string, error) {
	r.t.Helper()
	script, err := filepath.Abs(releaseCommitScript)
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", `set -euo pipefail
. "$1"
release_commit "release: v9.9.9" "$PWD/version.json" port || { echo "committed=$RELEASE_COMMITTED"; exit 1; }
git tag v9.9.9`, "bash", script)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r releaseRepo) headFiles() string {
	r.t.Helper()
	return r.git("show", "--name-status", "--no-renames", "--format=", "HEAD")
}

func TestReleaseCommitLeavesOtherStagedFiles(t *testing.T) {
	r := newReleaseRepo(t)
	r.write("version.json", "2\n")
	r.write("other.txt", "2\n")
	r.write(".wipnote/features/stray.html", "stray\n")
	r.git("add", "other.txt", ".wipnote/features/stray.html")
	r.write("other.txt", "3\n") // partly staged: the index holds 2, the file 3
	others := []string{"ls-files", "-s", "--", "other.txt", ".wipnote"}
	staged := r.git(others...)

	if out, err := r.release(); err != nil {
		t.Fatalf("release failed: %v\n%s", err, out)
	}
	if got, want := r.headFiles(), "M\tversion.json"; got != want {
		t.Errorf("release commit files = %q, want %q", got, want)
	}
	if got, want := r.git("diff", "--cached", "--name-only"), ".wipnote/features/stray.html\nother.txt"; got != want {
		t.Errorf("still staged = %q, want %q", got, want)
	}
	if got := r.git(others...); got != staged {
		t.Errorf("index entries = %q, want unchanged %q", got, staged)
	}
	if got := r.git("diff", "--name-only", "--", "other.txt"); got != "other.txt" {
		t.Errorf("unstaged = %q, want other.txt to stay partly staged", got)
	}
}

func TestReleaseCommitTakesNewAndDeletedPortFiles(t *testing.T) {
	r := newReleaseRepo(t)
	r.write("port/new.md", "new\n")
	if err := os.Remove(filepath.Join(r.dir, "port/old.md")); err != nil {
		t.Fatal(err)
	}

	if out, err := r.release(); err != nil {
		t.Fatalf("release failed: %v\n%s", err, out)
	}
	if got, want := r.headFiles(), "A\tport/new.md\nD\tport/old.md"; got != want {
		t.Errorf("release commit files = %q, want %q", got, want)
	}
}

func TestReleaseCommitWithNothingToCommit(t *testing.T) {
	r := newReleaseRepo(t)
	r.write("other.txt", "2\n")
	r.git("add", "other.txt")
	before := r.git("rev-parse", "HEAD")

	out, err := r.release()
	if err != nil {
		t.Fatalf("release failed: %v\n%s", err, out)
	}
	if got := r.git("rev-parse", "HEAD"); got != before {
		t.Errorf("HEAD moved to %s, want no commit", got)
	}
	if got, want := r.git("diff", "--cached", "--name-only"), "other.txt"; got != want {
		t.Errorf("still staged = %q, want %q", got, want)
	}
}

// strayMessage is the guard's own wording. git's commit summary also prints file
// names, so a name alone does not show that the guard spoke.
const strayMessage = "The new commit touches files outside the release paths:\n"

func (r releaseRepo) hook(name, body string) {
	r.t.Helper()
	r.write(".git/hooks/"+name, "#!/bin/sh\n"+body)
	if err := os.Chmod(filepath.Join(r.dir, ".git/hooks", name), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// refused runs a release that must fail on the stray file and tag nothing.
func (r releaseRepo) refused(stray string) string {
	r.t.Helper()
	out, err := r.release()
	if err == nil {
		r.t.Fatalf("release succeeded with a stray file in the commit\n%s", out)
	}
	if !strings.Contains(out, strayMessage+stray+"\n") {
		r.t.Errorf("output does not name %q as stray:\n%s", stray, out)
	}
	if !strings.Contains(out, "committed=false\n") {
		r.t.Errorf("a refused commit must not count as committed:\n%s", out)
	}
	if tags := r.git("tag"); tags != "" {
		r.t.Errorf("tags = %q, want none", tags)
	}
	return out
}

// A pre-commit hook can add a file to the commit even with an explicit path list.
func TestReleaseCommitUndoesARefusedCommit(t *testing.T) {
	r := newReleaseRepo(t)
	r.write("version.json", "2\n")
	r.write("hooked.txt", "x\n")
	r.hook("pre-commit", "git add hooked.txt\n")
	before := r.git("rev-parse", "HEAD")

	for _, run := range []string{"first run", "rerun"} {
		r.refused("hooked.txt")
		if got := r.git("rev-parse", "HEAD"); got != before {
			t.Errorf("%s: HEAD = %s, want the commit undone to %s", run, got, before)
		}
	}
	if got, want := r.git("diff", "--cached", "--name-only"), "version.json"; got != want {
		t.Errorf("staged = %q, want %q left in the index", got, want)
	}
}

func TestReleaseCommitKeepsHeadThatMoved(t *testing.T) {
	r := newReleaseRepo(t)
	r.write("version.json", "2\n")
	// Another process commits right after the release commit.
	r.hook("post-commit", `[ -e .git/late ] && exit 0
: > .git/late
unset GIT_INDEX_FILE
echo x > late.txt && git add late.txt && git commit -q -m theirs -- late.txt
`)

	out := r.refused("late.txt")
	if got, want := r.git("log", "--format=%s"), "theirs\nrelease: v9.9.9\nbase"; got != want {
		t.Errorf("log = %q, want both commits kept %q", got, want)
	}
	for _, want := range []string{"HEAD moved", "git rebase --onto"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

func TestReleaseCommitSeesStraySubmoduleWhenIgnored(t *testing.T) {
	r := newReleaseRepo(t)
	r.git("config", "diff.ignoreSubmodules", "all")
	r.write("version.json", "2\n")
	r.hook("pre-commit", "git update-index --add --cacheinfo 160000,"+r.git("rev-parse", "HEAD")+",sub\n")

	r.refused("sub")
}
