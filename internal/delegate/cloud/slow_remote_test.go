package cloud

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// slowRemote makes the project's remote wait before it sends the pack that holds
// the commit sha. Its list of branches stays fast.
func slowRemote(t *testing.T, r testRepo, sha, seconds string) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"pack": `wanted=$(cat); case "$wanted" in *` + sha + `*) sleep ` + seconds + ` ;; esac; printf '%s\n' "$wanted" | "$@"`,
		// git takes the hook from its command line, and not from the repository.
		"upload-pack": `exec git -c uploadpack.packObjectsHook="` + filepath.Join(dir, "pack") + `" upload-pack "$@"`,
	} {
		writeTestFile(t, filepath.Join(dir, name), "#!/bin/sh\n"+text+"\n")
		if err := os.Chmod(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, r.project, "config", "remote.origin.uploadpack", filepath.Join(dir, "upload-pack"))
}

// workAndReport pushes a work branch and a report branch from another clone, as the
// cloud does, and returns the commit of the work.
func workAndReport(t *testing.T, r testRepo) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "worker")
	runGit(t, r.project, "clone", "-q", r.github, dir)
	commit := func(file, branch string) string {
		runGit(t, dir, "checkout", "-q", "--detach", "origin/main")
		writeTestFile(t, filepath.Join(dir, file), "All "+file+" is done")
		runGit(t, dir, "add", file)
		runGit(t, dir, "commit", "-qm", file)
		runGit(t, dir, "push", "-q", "origin", "HEAD:refs/heads/"+branch)
		return runGit(t, dir, "rev-parse", "HEAD")
	}
	commit("result.md", reportBranch(testRun, 1))
	return commit("work", WorkBranch(testRun))
}

func setLimit(t *testing.T, limit *time.Duration, d time.Duration) {
	t.Helper()
	old := *limit
	*limit = d
	t.Cleanup(func() { *limit = old })
}

// A fetch may take longer than any other call.
func TestGather_ASlowFetchEnds(t *testing.T) {
	e := newEnv(t, "created abc")
	e.mustStart(StateStarted)
	work := workAndReport(t, e.testRepo)
	slowRemote(t, e.testRepo, work, "5")
	setLimit(t, &gitTimeout, 3*time.Second)
	began := time.Now()
	s, got, err := Gather(context.Background(), e.claude.Store, testRun, true)
	if err != nil || s.Body != "All result.md is done" || len(got.Commits) != 1 || got.Commits[0] != work {
		t.Errorf("collection = %+v, %v", got, err)
	}
	if d := time.Since(began); d < 5*time.Second {
		t.Errorf("the remote was not slow: %s", d)
	}
}

// A branch that is too large for the limit does not hide the report, and a later
// collection gets the rest.
func TestGather_ACutFetchKeepsTheReport(t *testing.T) {
	e := newEnv(t, "created abc")
	e.mustStart(StateStarted)
	work := workAndReport(t, e.testRepo)
	slowRemote(t, e.testRepo, work, "30")
	setLimit(t, &slowGitTimeout, 3*time.Second)
	s, got, err := Gather(context.Background(), e.claude.Store, testRun, true)
	if !errors.Is(err, context.DeadlineExceeded) || s.Body != "All result.md is done" || len(got.Reports) != 1 {
		t.Errorf("collection = %+v, %v", got, err)
	}
	if got.Missing || got.Head != work {
		t.Errorf("the work branch is called missing: %+v", got)
	}
	if heads := runGit(t, e.github, "for-each-ref", "--format=%(refname)"); strings.Contains(heads, "-result") {
		t.Errorf("the report is still public: %s", heads)
	}
	runGit(t, e.project, "config", "--unset", "remote.origin.uploadpack")
	s, got, err = Gather(context.Background(), e.claude.Store, testRun, true)
	if err != nil || s.Body != "All result.md is done" || len(got.Commits) != 1 {
		t.Errorf("the next collection = %+v, %v", got, err)
	}
}
