package oneshot

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// agyRuns runs agy argvs from a linked worktree of a project with a store. Its
// home folder is a temporary one, and its agy writes down the words it got.
type agyRuns struct {
	run   func(args ...string) (got []string, runID string)
	again func(runID string) []string // a second pane worker for the same run
	file  func(runID, name string) string
	save  func(settings string) // the user's agy settings file
	grant string                // the --settings value that carries the grant
	git   string                // the project's .git
}

// wipnote:size-ok: one fixture; its closures share the project, home and stub.
func newAgyRuns(t *testing.T) agyRuns {
	t.Helper()
	p := newProject(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	root, err := filepath.EvalSymlinks(p.dir)
	must(t, err)
	must(t, os.MkdirAll(filepath.Join(p.dir, ".wipnote", "bugs"), 0o755))
	git := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "first")
	wt := filepath.Join(root, ".claude", "worktrees", "w1")
	git("worktree", "add", "-q", "-b", "w1", wt)

	words, agy := filepath.Join(home, "words"), filepath.Join(home, "agy")
	must(t, os.WriteFile(agy, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+words+"'\n"), 0o755))
	got := func() []string {
		t.Helper()
		b, err := os.ReadFile(words)
		must(t, err)
		must(t, os.Remove(words))
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}

	r := agyRuns{git: root + "/.git", file: p.file}
	r.run = func(args ...string) ([]string, string) {
		t.Helper()
		o := p.options(append([]string{agy}, args...)...)
		o.Root, o.Cwd = p.dir, wt
		id := p.run(o).RunID
		return got(), id
	}
	r.again = func(runID string) []string {
		t.Helper()
		RunPane(context.Background(), PaneOptions{Store: p.store, RunID: runID, Out: io.Discard, Ledger: p.ledger, Poll: 10 * time.Millisecond})
		return got()
	}
	r.save = func(settings string) {
		t.Helper()
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		must(t, os.MkdirAll(dir, 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600))
	}
	var rules []string
	for _, dir := range []string{root + "/.wipnote", r.git + "/objects", r.git + "/refs", r.git + "/logs", r.git + "/worktrees/w1"} {
		rules = append(rules, `"read_file(`+dir+`)"`, `"write_file(`+dir+`)"`)
	}
	rules = append(rules, `"read_file(`+r.git+`)"`)
	var deny []string
	for _, name := range []string{"config.worktree", "commondir", "gitdir", "modules"} {
		deny = append(deny, `"write_file(`+r.git+`/worktrees/w1/`+name+`)"`)
	}
	r.grant = `{"permissions":{"allow":[` + strings.Join(rules, ",") + `],"deny":[` + strings.Join(deny, ",") + `]}}`
	return r
}

// A one-shot agy run meets the same sandbox as a worker, so it gets the same
// session-only grant, in front of the caller's own words. The caller's
// read-only choice and own settings leave the words as given.
func TestRun_AntigravityGetsTheStoreGrant(t *testing.T) {
	r := newAgyRuns(t)
	for _, c := range []struct {
		args    string
		granted bool
	}{
		{"-p x", true},
		{"--mode auto -p x", true},
		{"--mode plan -p x", false},
		{"-p x --mode=plan", false},
		{"--sandbox -p x", false},
		{"--settings {} -p x", false},
	} {
		want := strings.Fields(c.args)
		if c.granted {
			want = append([]string{"--settings", r.grant}, want...)
		}
		if got, _ := r.run(strings.Fields(c.args)...); !slices.Equal(got, want) {
			t.Errorf("%s: agy got %q\nwant %q", c.args, got, want)
		}
	}
}

// The grant is worked out when agy starts and never saved: a second start of
// the same run follows the settings of that moment.
func TestRun_AntigravityGrantIsNotSavedWithTheRun(t *testing.T) {
	r := newAgyRuns(t)
	got, id := r.run("-p", "x")
	if !slices.Contains(got, r.grant) {
		t.Fatalf("first start: agy got %q, want the grant", got)
	}
	if job := r.file(id, runstore.FileJob); strings.Contains(job, "write_file") {
		t.Errorf("the run folder holds the grant: %s", job)
	}
	r.save(`{"agentMode":"plan"}`)
	if got, want := r.again(id), []string{"-p", "x"}; !slices.Equal(got, want) {
		t.Fatalf("second start after a read-only choice: agy got %q, want %q", got, want)
	}
}

// A run that cannot commit says so in its log, and still runs.
func TestRun_AntigravitySaysWhyTheGitFoldersAreLeftOut(t *testing.T) {
	r := newAgyRuns(t)
	must(t, os.RemoveAll(filepath.Join(r.git, "logs")))
	must(t, os.Symlink(filepath.Join(r.git, "hooks"), filepath.Join(r.git, "logs")))
	got, id := r.run("-p", "x")
	if log := r.file(id, runstore.FileCleanLog); strings.Contains(strings.Join(got, " "), r.git) || !strings.Contains(log, "symlink") {
		t.Fatalf("agy got %q, log %q", got, log)
	}
}

// With no store and no repository there is nothing to grant, and the argv
// stays the caller's.
func TestRun_AntigravityWithNothingToGrantRunsAsGiven(t *testing.T) {
	p := newProject(t)
	res := p.run(p.options("agy", "-p", "x"))
	rf, err := p.store.Run(res.RunID)
	must(t, err)
	job, err := readJob(rf)
	must(t, err)
	if want := []string{"agy", "-p", "x"}; !slices.Equal(job.Argv, want) {
		t.Fatalf("argv = %q, want %q", job.Argv, want)
	}
	if last := p.file(res.RunID, runstore.FileLastMD); last != "the agy answer\n" {
		t.Fatalf("last.md %q", last)
	}
}
