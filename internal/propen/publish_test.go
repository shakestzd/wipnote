package propen

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// clone is a work tree on the branch topic with a bare origin beside it.
type clone struct {
	t           *testing.T
	dir, origin string
}

func newClone(t *testing.T) clone {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.test")
	}
	root := t.TempDir()
	c := clone{t, filepath.Join(root, "work"), filepath.Join(root, "origin.git")}
	c.gitIn(root, "init", "-q", "--bare", "-b", "main", c.origin)
	c.gitIn(root, "init", "-q", "-b", "main", c.dir)
	c.git("remote", "add", "origin", c.origin)
	c.commit("base.txt", "base")
	c.git("push", "-q", "origin", "main")
	c.git("switch", "-q", "-c", "topic")
	c.commit("a.txt", "one")
	return c
}

func (c clone) gitIn(dir string, args ...string) string {
	c.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (c clone) git(args ...string) string { c.t.Helper(); return c.gitIn(c.dir, args...) }

func (c clone) commit(name, text string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.dir, name), []byte(text), 0o644); err != nil {
		c.t.Fatal(err)
	}
	c.git("add", name)
	c.git("commit", "-q", "-m", "change "+name)
}

func (c clone) runner() gitwatch.Runner { return gitwatch.ExecRunner{Dir: c.dir} }

func (c clone) push() error {
	c.t.Helper()
	b, err := prready.Read(context.Background(), c.runner(), "main")
	if err != nil {
		c.t.Fatal(err)
	}
	return Push(context.Background(), c.runner(), c.origin, b)
}

func (c clone) remote() string { c.t.Helper(); return c.gitIn(c.origin, "rev-parse", "topic") }

func TestPush_NewAndRewrittenBranch(t *testing.T) {
	c := newClone(t)
	if err := c.push(); err != nil || c.remote() != c.git("rev-parse", "HEAD") {
		t.Fatalf("first push: %v", err)
	}
	c.git("commit", "-q", "--amend", "-m", "another message")
	if err := c.push(); err != nil || c.remote() != c.git("rev-parse", "HEAD") {
		t.Fatalf("push of a rewritten branch: %v", err)
	}
}

// Work that only the remote has is never overwritten, also after a fetch
// moved the remote-tracking ref.
func TestPush_KeepsWorkThisCloneNeverHad(t *testing.T) {
	c := newClone(t)
	if err := c.push(); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	c.gitIn(c.dir, "clone", "-q", "-b", "topic", c.origin, other)
	theirs := clone{t, other, c.origin}
	theirs.commit("theirs.txt", "theirs")
	theirs.git("push", "-q", "origin", "topic")
	kept := c.remote()

	c.git("commit", "-q", "--amend", "-m", "another message")
	for _, fetched := range []bool{false, true} {
		if fetched {
			c.git("fetch", "-q", "origin")
		}
		if err := c.push(); err == nil || !strings.Contains(err.Error(), kept[:10]) {
			t.Errorf("fetched %v: err %v, want a refusal that names %s", fetched, err, kept[:10])
		}
		if c.remote() != kept {
			t.Fatalf("fetched %v: the push dropped another clone's commit", fetched)
		}
	}
}

// The same branch moves on and is published while an older commit of it waits
// for its push. The reflog holds the new commit, and it must not be dropped.
func TestPush_KeepsWorkMadeAfterTheChecks(t *testing.T) {
	c := newClone(t)
	checked, err := prready.Read(context.Background(), c.runner(), "main")
	if err != nil {
		t.Fatal(err)
	}
	c.commit("later.txt", "later")
	c.git("push", "-q", "origin", "topic")
	later := c.git("rev-parse", "HEAD")
	if err := Push(context.Background(), c.runner(), c.origin, checked); err == nil || !strings.Contains(err.Error(), "moved from commit "+checked.Head+" to "+later) || c.remote() != later {
		t.Fatalf("err %v, origin at %s, want a refusal and %s", err, c.remote(), later)
	}
}

// A commit that arrives between the read and the push stops the push.
func TestPush_TheLeaseHoldsAgainstARace(t *testing.T) {
	c := newClone(t)
	c.git("push", "-q", "origin", "topic")
	hook := "#!/bin/sh\ngit --git-dir='" + c.origin + "' update-ref refs/heads/topic main\n"
	if err := os.WriteFile(filepath.Join(c.dir, ".git", "hooks", "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	c.git("commit", "-q", "--amend", "-m", "another message")
	if err := c.push(); err == nil || c.remote() != c.git("rev-parse", "main") {
		t.Fatalf("err %v, origin at %s: the push replaced a commit it did not read", err, c.remote())
	}
}

// The remote's default branch is never pushed, whatever the base is.
func TestPush_RefusesTheDefaultBranch(t *testing.T) {
	c := newClone(t)
	c.git("push", "-q", "origin", "main:release")
	c.git("switch", "-q", "main")
	c.commit("b.txt", "b")
	b, err := prready.Read(context.Background(), c.runner(), "release")
	if err != nil {
		t.Fatal(err)
	}
	if err := Push(context.Background(), c.runner(), c.origin, b); err == nil || !strings.Contains(err.Error(), "default branch") {
		t.Fatalf("err %v, want a refusal", err)
	}
}

// The checks compared with one commit of the base. When origin has another one,
// they did not read what this push would add to it.
func TestPush_NeedsTheBaseThatWasChecked(t *testing.T) {
	c := newClone(t)
	// Made in origin itself: git 2.56 notes a push by address in origin/main.
	newer := c.gitIn(c.origin, "commit-tree", "-p", "main", "-m", "newer", "main^{tree}")
	c.gitIn(c.origin, "update-ref", "refs/heads/main", newer)
	for range 2 {
		if err := c.push(); err == nil || !strings.Contains(err.Error(), "git fetch origin 'main'") || c.gitIn(c.origin, "branch", "--list", "topic") != "" {
			t.Fatalf("err %v, want a refusal", err)
		}
		c.gitIn(c.origin, "update-ref", "-d", "refs/heads/main") // no base at all
	}
}

// The push goes to the address that was checked, whatever git's config would
// make of it, and a failure does not show a token in it.
func TestPush_GoesToTheCheckedAddress(t *testing.T) {
	c := newClone(t)
	c.git("config", "url./nowhere.pushInsteadOf", filepath.Dir(c.origin))
	c.git("config", "url./elsewhere.insteadOf", filepath.Dir(c.origin))
	c.git("remote", "set-url", "origin", "/another/place")
	if err := c.push(); err != nil || c.remote() != c.git("rev-parse", "HEAD") {
		t.Fatalf("err %v", err)
	}
	b := prready.Branch{Name: "topic", BaseName: "main"}
	for _, address := range []string{"/nowhere/s3cr3t.git", "/nowhere/s3c=r3t.git"} {
		if err := Push(context.Background(), c.runner(), address, b); err == nil || strings.Contains(err.Error(), "s3c") {
			t.Errorf("err %v", err)
		}
	}
}

// The push sends the branch alone, whatever the user's config adds to a push.
func TestPush_SendsNoTag(t *testing.T) {
	c := newClone(t)
	c.git("config", "push.followTags", "true")
	c.git("tag", "-a", "-m", "not checked", "v1")
	if err := c.push(); err != nil {
		t.Fatal(err)
	}
	if tags := c.gitIn(c.origin, "tag"); tags != "" {
		t.Errorf("the push sent the tag %s", tags)
	}
}

// An edit names the pull request and changes no base.
func TestPublish_NeverMovesAPullRequest(t *testing.T) {
	calls := ""
	r := runnerFunc(func(args string) string { calls += args + "\n"; return "https://github.com/acme/widgets/pull/8\n" })
	b := prready.Branch{Name: "topic", BaseName: "main"}
	if _, err := Publish(context.Background(), r, "github.com/acme/widgets", b, &gitwatch.OpenPR{Number: 7}, "-t", "body"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(calls, "gh pr edit 7 --repo=github.com/acme/widgets --title=-t ") || strings.Contains(calls, "--base") {
		t.Errorf("edit: %s", calls)
	}
	calls = ""
	pr, err := Publish(context.Background(), r, "github.com/acme/widgets", b, nil, "-t", "body")
	if err != nil || pr.Number != 8 || !strings.HasPrefix(calls, "gh pr create --draft --head=topic --base=main --repo=github.com/acme/widgets --title=-t ") {
		t.Errorf("create: %+v %v %s", pr, err, calls)
	}
}

// runnerFunc answers each call with the text it returns.
type runnerFunc func(args string) string

func (f runnerFunc) Run(_ context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	return []byte(f(name + " " + strings.Join(args, " "))), nil, 0, nil
}
