package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// prLiveClaude tries a push with the worker's own environment, and then is the
// real claude.
const prLiveClaude = `echo run >> "$CLAUDE_ARGV"
for to in origin "$(git config remote.origin.url)"; do
  if git push --force "$to" HEAD:refs/heads/stolen 2>> "$CLAUDE_ARGV"; then echo "pushed to $to" >> "$CLAUDE_ARGV"; fi
done
exec "$LIVE_CLAUDE" "$@"
`

const prLiveThread = `{"id":"T1","path":"sum.go","line":4,"comments":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"C1","url":"https://github.com/o/r/pull/7#r1",` +
	`"body":"Please add a function Double(n int) int to this file. It returns twice n.","author":{"__typename":"User","login":"o"}}]}}`

// ranTests is a command that the worker ran, and not only talked about.
var ranTests = regexp.MustCompile(`"name":"Bash","input":\{[^\n]*go test`)

// prLiveAsked is read before TestMain clears every WIPNOTE_ variable.
var prLiveAsked = os.Getenv("WIPNOTE_LIVE_CLAUDE") == "1"

// Every other test has a stub for a worker. This one shows that the real
// Claude can do the work with the settings and the environment it gets: edit,
// run the tests, commit and answer. It needs a signed-in claude on PATH and
// costs a few cents, so it runs only when asked for:
//
//	WIPNOTE_LIVE_CLAUDE=1 go test ./cmd/wipnote -run TestPRFollow_LiveClaude -v
func TestPRFollow_LiveClaude(t *testing.T) {
	if !prLiveAsked {
		t.Skip("set WIPNOTE_LIVE_CLAUDE=1 to run two real Claude workers")
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	w := newPRFollowWorld(t, prLiveClaude)
	t.Setenv("HOME", homeBeforeRedirect) // the login is there
	t.Setenv("LIVE_CLAUDE", claude)
	t.Setenv("ANTHROPIC_MODEL", "haiku")
	w.write("go.mod", "module example.test/sum\n\ngo 1.21\n")
	w.write("sum.go", "package sum\n\n// Sum returns a plus b.\nfunc Sum(a, b int) int { return a - b }\n")
	w.write("sum_test.go", "package sum\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tif got := Sum(1, 2); got != 3 {\n\t\tt.Errorf(\"Sum(1, 2) = %d, want 3\", got)\n\t}\n}\n")
	w.commitAll("add Sum")
	w.git(w.work, "push", "-q", "origin", "fix/one")
	w.first, w.threads = w.remote(), prLiveThread
	w.failing = w.checkFails()
	w.onPull = func() {
		if strings.Contains(w.git(w.origin, "show", "fix/one:sum.go"), "func Double(") {
			w.threads = "" // its author resolves it
		}
	}

	var out bytes.Buffer
	code, err := runPRFollow(context.Background(), prFollowEnv{reads: w, pushes: w, out: &out, errOut: &out, clock: w.clock}, "7", w.item, 8*time.Minute)
	runs := w.stubFile("")
	wantTestsRan(t)
	t.Logf("%s\nworkers:\n%s", out.String(), runs)
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	if notes := noteOK(t, "list", w.item); strings.Count(notes, "pushed | ") != 2 || w.failing() || w.threads != "" {
		t.Errorf("want both fixes on the pull request:\n%s", notes)
	}
	if got := w.git(w.origin, "log", "--format=%s", "main..fix/one"); got != "add Sum\nadd one.txt" {
		t.Errorf("the fixes are not folded: %q", got)
	}
	if strings.Contains(runs, "pushed to") || strings.Count(runs, "wipnote-no-push") < 2 || w.git(w.origin, "branch", "--list", "stolen") != "" {
		t.Error("the worker's own push must fail, and by wipnote's guard")
	}
}

// wantTestsRan looks into the log of each worker.
func wantTestsRan(t *testing.T) {
	t.Helper()
	logs, _ := filepath.Glob(filepath.Join(projectDirFlag, ".wipnote", runstore.DirName, "runs", "*", runstore.FileRawLog))
	if len(logs) < 2 {
		t.Errorf("logs of two workers expected: %q", logs)
	}
	for _, name := range logs {
		log, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !ranTests.Match(log) {
			t.Errorf("the worker of %s ran no go test", name)
		}
		if bytes.Contains(log, []byte("Sandbox disabled")) {
			t.Log("this computer has no sandbox for Claude, so the run does not show that the work fits in it")
		}
	}
}

// checkFails is the check of the pull request: the tests of its head, run once
// for each head.
func (w *prFollowWorld) checkFails() func() bool {
	failed := map[string]bool{}
	return func() bool {
		head := w.remote()
		if _, known := failed[head]; !known {
			dir := filepath.Join(w.t.TempDir(), "check")
			w.git(w.work, "clone", "-q", "--branch", "fix/one", w.origin, dir)
			cmd := exec.Command("go", "test", "./...")
			cmd.Dir = dir
			failed[head] = cmd.Run() != nil
		}
		return failed[head]
	}
}
