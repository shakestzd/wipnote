package cloud

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

func prepare(t *testing.T, r testRepo, branch string) (clone, string, error) {
	t.Helper()
	c := cloneFor(filepath.Join(r.project, ".wipnote", "delegate"))
	commit, err := c.prepare(context.Background(), r.project, branch)
	return c, commit, err
}

func mustPrepare(t *testing.T, r testRepo, branch, want string) clone {
	t.Helper()
	c, got, err := prepare(t, r, branch)
	if err != nil || got != want {
		t.Fatalf("prepare(%s) = %q, %v; want %s", branch, got, err, want)
	}
	if head, on := runGit(t, c.dir, "rev-parse", "HEAD"), runGit(t, c.dir, "branch", "--show-current"); head != want || on != branch {
		t.Fatalf("clone is on %s at %s, want %s at %s", on, head, branch, want)
	}
	return c
}

func TestClone_IsOwnedByWipnoteAndReused(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	first := mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
	if !strings.HasPrefix(first.dir, paths.DataDir()+string(filepath.Separator)) || strings.HasPrefix(first.dir, r.project) {
		t.Fatalf("clone is at %s", first.dir)
	}
	if got := runGit(t, first.dir, "config", "remote.origin.url"); got != r.url {
		t.Fatalf("clone's remote is %s", got)
	}
	tip := r.branch("feature/one")
	r.push("feature/one")
	if again := mustPrepare(t, r, "feature/one", tip); again.dir != first.dir {
		t.Fatalf("a second start used %s, not %s", again.dir, first.dir)
	}
}

func TestClone_TakesNothingUncommitted(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	writeTestFile(t, filepath.Join(r.project, "base.txt"), "changed\n")
	writeTestFile(t, filepath.Join(r.project, "untracked.txt"), "x\n")
	writeTestFile(t, filepath.Join(r.project, "staged.txt"), "x\n")
	runGit(t, r.project, "add", "staged.txt")
	c := mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
	if files := runGit(t, c.dir, "ls-files"); files != "base.txt" {
		t.Fatalf("clone tracks %q", files)
	}
	entries, _ := os.ReadDir(c.dir)
	if data, _ := os.ReadFile(filepath.Join(c.dir, "base.txt")); string(data) != "base.txt\n" || len(entries) != 2 {
		t.Fatalf("clone holds %v, base.txt = %q", entries, data)
	}
}

func TestClone_RefusesABaseThatIsNotOnGitHub(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	r.branch("never-pushed")
	r.branch("ahead")
	r.push("ahead")
	r.commit("later.txt")
	for _, branch := range []string{"never-pushed", "ahead"} {
		_, _, err := prepare(t, r, branch)
		want := "git -C '" + r.project + "' push -u origin '" + branch + "'"
		if !errors.Is(err, ErrNotOnGitHub) || !strings.Contains(err.Error(), want) {
			t.Errorf("prepare(%s) = %v, want a refusal with %s", branch, err, want)
		}
	}
	if refs := runGit(t, r.github, "for-each-ref", "refs/heads/never-pushed"); refs != "" {
		t.Errorf("the branch was pushed: %s", refs)
	}
	if _, _, err := prepare(t, r, "no-such-branch"); !errors.Is(err, ErrNoBranch) {
		t.Errorf("an unknown branch gave %v", err)
	}
}

func TestClone_BranchOnlyOnGitHubOrAheadThere(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	tip := r.branch("topic")
	r.push("topic")
	runGit(t, r.project, "reset", "-q", "--hard", "HEAD~1")
	mustPrepare(t, r, "topic", tip)
	runGit(t, r.project, "checkout", "-q", "main")
	runGit(t, r.project, "branch", "-D", "topic")
	mustPrepare(t, r, "topic", tip)
}

// A branch that was rewritten or deleted on GitHub leaves commits in the clone
// that GitHub no longer has. They came from there, so they are no one's work.
func TestClone_RewrittenBranchIsNotLocalWork(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	old := r.branch("topic")
	r.push("topic")
	mustPrepare(t, r, "topic", old)
	runGit(t, r.project, "commit", "-q", "--amend", "-m", "rewritten")
	r.push("topic")
	mustPrepare(t, r, "topic", runGit(t, r.project, "rev-parse", "HEAD"))
	runGit(t, r.project, "push", "-q", "origin", ":topic")
	mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
	mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
}

func TestClone_RefusesLocalWorkAndKeepsIt(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, dir string){
		"changed file":   func(t *testing.T, dir string) { writeTestFile(t, filepath.Join(dir, "base.txt"), "mine\n") },
		"untracked file": func(t *testing.T, dir string) { writeTestFile(t, filepath.Join(dir, "mine.txt"), "mine\n") },
		"ignored file":   func(t *testing.T, dir string) { writeTestFile(t, filepath.Join(dir, "config.local"), "mine\n") },
		"stash": func(t *testing.T, dir string) {
			writeTestFile(t, filepath.Join(dir, "base.txt"), "mine\n")
			runGit(t, dir, "stash")
		},
		"commit": func(t *testing.T, dir string) { runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "mine") },
		"commit on another branch": func(t *testing.T, dir string) {
			runGit(t, dir, "checkout", "-q", "-b", "mine")
			runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "mine")
			runGit(t, dir, "checkout", "-q", "main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newTestRepo(t)
			writeTestFile(t, filepath.Join(r.project, ".gitignore"), "*.local\n")
			r.commitAll()
			r.push("main")
			c := mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
			change(t, c.dir)
			state := func() string {
				return runGit(t, c.dir, "status", "--porcelain", "--ignored") + runGit(t, c.dir, "for-each-ref") + runGit(t, c.dir, "rev-parse", "HEAD")
			}
			before := state()
			_, _, err := prepare(t, r, "main")
			if !errors.Is(err, ErrCloneChanged) || !strings.Contains(err.Error(), c.dir) {
				t.Fatalf("prepare = %v, want a refusal that names %s", err, c.dir)
			}
			if state() != before {
				t.Fatal("the refusal changed the clone")
			}
		})
	}
}

func TestClone_RefusesABranchThatIsNoBranchName(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	for _, bad := range []string{"", "--upload-pack=x", "a b", "a..b", "@{-1}"} {
		if _, _, err := prepare(t, r, bad); err == nil {
			t.Errorf("branch %q was accepted", bad)
		}
	}
}

func TestClone_IgnoresAGitHooksLocation(t *testing.T) {
	r := newTestRepo(t)
	want := runGit(t, r.project, "rev-parse", "main")
	other := t.TempDir()
	runGit(t, other, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	c, got, err := prepare(t, r, "main")
	os.Unsetenv("GIT_DIR")
	if err != nil || got != want || runGit(t, c.dir, "branch", "--show-current") != "main" {
		t.Fatalf("prepare under GIT_DIR = %q, %v", got, err)
	}
}

// The fetch of a refused start already moved the clone's view of the branch, so
// the commit the clone is on is on no GitHub branch any more.
func TestClone_RefusedStartAfterARewriteIsNotLocalWork(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	old := r.branch("topic")
	r.push("topic")
	mustPrepare(t, r, "topic", old)
	runGit(t, r.project, "commit", "-q", "--amend", "-m", "rewritten")
	r.push("topic")
	runGit(t, r.project, "reset", "-q", "--hard", old)
	if _, _, err := prepare(t, r, "topic"); !errors.Is(err, ErrNotOnGitHub) {
		t.Fatalf("prepare = %v", err)
	}
	mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
}

// An ignored file on one branch can be a tracked file on the next one, and git
// overwrites ignored files unless it is told not to.
func TestClone_IgnoredFileSurvivesTheNextBranch(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	writeTestFile(t, filepath.Join(r.project, ".gitignore"), "config.local\n")
	r.commitAll()
	r.push("main")
	runGit(t, r.project, "checkout", "-q", "-b", "topic")
	writeTestFile(t, filepath.Join(r.project, "config.local"), "theirs\n")
	runGit(t, r.project, "add", "-f", "config.local")
	runGit(t, r.project, "commit", "-qm", "track it")
	r.push("topic")
	c := mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
	mine := filepath.Join(c.dir, "config.local")
	writeTestFile(t, mine, "mine\n")
	if _, _, err := prepare(t, r, "topic"); !errors.Is(err, ErrCloneChanged) || !strings.Contains(err.Error(), "config.local") {
		t.Errorf("prepare = %v", err)
	}
	// The file can also appear after the check, while the fetch runs.
	runGit(t, c.dir, "fetch", "-q", "origin")
	if err := c.checkout(context.Background(), "topic"); err == nil {
		t.Error("checkout went over the ignored file")
	}
	if data, _ := os.ReadFile(mine); string(data) != "mine\n" {
		t.Errorf("the ignored file now holds %q", data)
	}
}

func snapshot(t *testing.T, c clone) string {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(c.dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	return string(config) + runGit(t, c.dir, "for-each-ref") + runGit(t, c.dir, "rev-parse", "HEAD")
}

// The clone keeps the history of every branch it started, so a project that
// changes its remote must not reuse it.
func TestClone_BelongsToOneRepository(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	c := mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
	other := newTestRepo(t)
	runGit(t, r.project, "remote", "set-url", "origin", other.url)
	r.push("main")
	before := snapshot(t, c)
	_, _, err := prepare(t, r, "main")
	if !errors.Is(err, ErrOtherRepository) || !strings.Contains(err.Error(), c.dir) {
		t.Fatalf("prepare = %v", err)
	}
	if snapshot(t, c) != before {
		t.Fatal("the refusal changed the clone")
	}
	runGit(t, r.project, "remote", "set-url", "origin", "git@github.com:Acme/"+r.name+".git")
	mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
}

func TestClone_RefusesAFolderWipnoteDidNotMake(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	c := cloneFor(filepath.Join(r.project, ".wipnote", "delegate"))
	runGit(t, ".", "init", "-q", c.dir)
	if _, _, err := prepare(t, r, "main"); !errors.Is(err, ErrOtherRepository) {
		t.Fatalf("prepare = %v", err)
	}
}

func TestClone_RefusesARemoteThatIsNotGitHub(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	runGit(t, r.project, "remote", "set-url", "origin", "https://gitlab.com/hunter2/app.git")
	c, _, err := prepare(t, r, "main")
	if !errors.Is(err, ErrNotGitHub) || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("prepare = %v", err)
	}
	if _, err := os.Stat(c.dir); !os.IsNotExist(err) {
		t.Fatalf("a refused remote left a clone: %v", err)
	}
}

func TestParseRepository(t *testing.T) {
	t.Parallel()
	for _, url := range []string{
		"https://github.com/acme/app", "https://github.com/Acme/App.git", "https://user:pw@github.com/acme/app.git/",
		"git@github.com:acme/app.git", "ssh://git@github.com/acme/app", "ssh://git@github.com:22/acme/app.git",
	} {
		if got, ok := parseRepository(url); !ok || got != "github.com/acme/app" {
			t.Errorf("parseRepository(%q) = %q, %v", url, got, ok)
		}
	}
	for _, url := range []string{
		"", "/srv/app.git", "../app.git", "https://github.com/acme", "https://github.com@evil.example/acme/app",
		"https://github.com.evil.example/acme/app", "https://evil.example/github.com/acme/app", "-x@github.com:acme/app",
		"https://github.com/acme/app\nhttps://github.com/acme/other", "https://github.com/acme/app/tree/main",
	} {
		if got, ok := parseRepository(url); ok {
			t.Errorf("parseRepository(%q) = %q", url, got)
		}
	}
}

func TestClone_RefusesARemoteWithACredential(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	c := mustPrepare(t, r, "main", runGit(t, r.project, "rev-parse", "main"))
	before := snapshot(t, c)
	for _, url := range []string{
		"https://user:hunter2@github.com/acme/" + r.name, "https://hunter2@github.com/acme/" + r.name, "https://:hunter2@github.com/acme/" + r.name,
		"HTTPS://hunter2:x-oauth-basic@github.com/acme/" + r.name, "ssh://git:hunter2@github.com/acme/" + r.name,
		"git:hunter2@github.com:acme/" + r.name, "https://user:hunter2@gitlab.com/acme/app",
	} {
		runGit(t, r.project, "remote", "set-url", "origin", url)
		_, _, err := prepare(t, r, "main")
		if !errors.Is(err, ErrURLSecret) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("a remote with a credential gave %v", err)
		}
	}
	if snapshot(t, c) != before {
		t.Error("a refusal changed the clone")
	}
}

func TestClone_WantsAPlaceOutsideTheProject(t *testing.T) {
	r := newTestRepo(t)
	store := filepath.Join(r.project, ".wipnote", "delegate")
	check := func() error { return cloneFor(store).checkPlace(context.Background(), store, r.project) }
	if err := check(); err != nil {
		t.Fatalf("a home outside the project: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r.project, link); err != nil {
		t.Fatal(err)
	}
	for _, home := range []string{"", "home", r.project, filepath.Join(r.project, "sub", "home"), filepath.Join(link, "home")} {
		t.Setenv("HOME", home)
		if err := check(); !errors.Is(err, ErrClonePlace) {
			t.Errorf("home %q gave %v", home, err)
		}
	}
	if _, err := os.Stat(filepath.Join(r.project, ".wipnote", "cloud")); !os.IsNotExist(err) {
		t.Errorf("the check made a folder: %v", err)
	}
}
