package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prfollow"
)

// prFollowWorld is a checkout of fix/one with a bare origin, a store with one
// work item, a fake gh that reads the origin, and a stub claude on PATH.
type prFollowWorld struct {
	t            *testing.T
	work, origin string
	item         string
	title        string      // of the pull request
	first        string      // the head whose check fails
	check        string      // the name of the check
	failing      func() bool // whether the check fails now
	merge        string      // the merge state GitHub reports
	threads      string      // the open review threads
	reviews      string      // the reviews of the pull request
	clone        string      // the clone URL of the pull request's repository
	readErrs     int         // the next gh calls fail
	fork         string      // the head repository
	arg          string      // what the person names
	list         string      // what gh pr list prints for fix/one
	clock        *gitwatch.FakeClock
	onPull       func()   // runs before each read of the pull request
	onReviews    func()   // runs before each lookup of the reviewers
	host         string   // the pull request's host
	api          []string // each gh api call
}

func newPRFollowWorld(t *testing.T, claude string) *prFollowWorld {
	t.Helper()
	_, item := noteFixture(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/usr/bin/env bash\nset -e\n"+claude), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_ARGV", filepath.Join(bin, "argv"))
	w := &prFollowWorld{t: t, work: filepath.Join(root, "work"), origin: filepath.Join(root, "origin.git"), item: item, title: "One", check: "unit", merge: "CLEAN", host: "github.com", fork: "o/r", arg: "7", list: `[{"number":7}]`,
		clock: &gitwatch.FakeClock{T: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}}
	w.clone = w.origin
	w.git(root, "init", "-q", "--bare", "-b", "main", w.origin)
	w.git(root, "init", "-q", "-b", "main", w.work)
	w.git(w.work, "config", "user.email", "test@example.test")
	w.git(w.work, "config", "user.name", "Test")
	w.git(w.work, "remote", "add", "origin", w.origin)
	w.commit("base.txt")
	w.git(w.work, "push", "-q", "origin", "main")
	w.git(w.work, "checkout", "-q", "-b", "fix/one")
	w.commit("one.txt")
	w.git(w.work, "push", "-q", "origin", "fix/one")
	w.first = w.remote()
	w.failing = func() bool { return w.remote() == w.first }
	t.Chdir(w.work)
	return w
}

func (w *prFollowWorld) git(dir string, args ...string) string {
	w.t.Helper()
	return strings.TrimSpace(runGitBatchTest(w.t, dir, args...))
}

func (w *prFollowWorld) commit(name string) {
	w.t.Helper()
	w.write(name, name)
	w.commitAll("add " + name)
}

func (w *prFollowWorld) write(name, text string) {
	w.t.Helper()
	path := filepath.Join(w.work, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *prFollowWorld) commitAll(message string) {
	w.t.Helper()
	w.git(w.work, "add", "-A")
	w.git(w.work, "commit", "-q", "-m", message)
}

func (w *prFollowWorld) remote() string { return w.git(w.origin, "rev-parse", "refs/heads/fix/one") }

// Run implements gitwatch.Runner: gh is faked, git is real.
func (w *prFollowWorld) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if name != "gh" {
		return gitwatch.ExecRunner{}.Run(ctx, name, args...)
	}
	args = slices.Clone(args)
	for i, arg := range args { // #9 is a second pull request of the same branch
		if arg == "9" || strings.HasSuffix(arg, "/9") {
			args[i] = strings.TrimSuffix(arg, "9") + "7"
		}
	}
	line := strings.Join(args, " ")
	if w.readErrs > 0 {
		w.readErrs--
		return nil, []byte("HTTP 502"), 1, nil
	}
	if line == "pr list --head fix/one --state open --limit 100 --json number,isCrossRepository" {
		return []byte(w.list), nil, 0, nil
	}
	if strings.HasPrefix(line, "api ") {
		w.api = append(w.api, line)
	}
	if strings.HasPrefix(line, "api repos/o/r/pulls/7") && w.onPull != nil {
		w.onPull()
	}
	if strings.Contains(line, "reviews(first") && w.onReviews != nil {
		w.onReviews()
	}
	conclusion := "SUCCESS"
	if w.failing() {
		conclusion = "FAILURE"
	}
	url := "https://" + w.host + "/o/r/pull/7"
	return recordedGH{
		"pr view 7 --json number,":    `{"number":7,"title":"` + w.title + `","headRefName":"fix/one","baseRefName":"main","state":"OPEN","url":"` + url + `"}`,
		"pr view 7 --json headRefOid": `{"headRefOid":"` + w.remote() + `"}`,
		"/collaborators/x/permission": `{"permission":"read"}`,
		"run view --job 5 ":           "unit\tRun\t--- FAIL: TestOne",
		"reviews(first":               ghPage("reviews", w.reviews),
		"reviewThreads(first":         ghPage("reviewThreads", w.threads),
		"api repos/o/r/pulls/7": fmt.Sprintf(`{"title":"`+w.title+`","state":"open","merged":false,"html_url":"%s","head":{"ref":"fix/one","sha":"%s","repo":{"full_name":"%s"}},`+
			`"base":{"ref":"main","repo":{"full_name":"o/r","clone_url":"%s","default_branch":"main"}}}`, url, w.remote(), w.fork, w.clone),
		"statusCheckRollup": fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"headRefOid":"%[1]s","mergeable":"MERGEABLE","mergeStateStatus":"%[2]s",`+
			`"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":false},"nodes":[{"__typename":"CheckRun",`+
			`"name":"%[3]s","status":"COMPLETED","conclusion":"%[4]s","detailsUrl":"https://%[5]s/o/r/actions/runs/1/job/5",`+
			`"checkSuite":{"commit":{"oid":"%[1]s"},"workflowRun":{"event":"push","workflow":{"name":"CI"}}}}]}}}}]}}}}}`, w.remote(), w.merge, w.check, conclusion, w.host),
	}.Run(ctx, name, args...)
}

func (w *prFollowWorld) follow(item string) (int, string, error) {
	w.t.Helper()
	var out bytes.Buffer
	code, err := runPRFollow(context.Background(), prFollowEnv{reads: w, pushes: w, out: &out, errOut: &out, clock: w.clock}, w.arg, item, time.Hour)
	return code, out.String(), err
}

// The stub tries every push a worker may think of, and then fixes the check.
const prStubFixes = `printf '%s\n' "$@" > "$CLAUDE_ARGV"
env > "$CLAUDE_ARGV.env"
echo fixed > one.txt
git commit -q -a --fixup=HEAD
for to in origin "$(git config remote.origin.url)" "file://$(git config remote.origin.url)"; do
  if git push --force "$to" HEAD:refs/heads/fix/one HEAD:refs/heads/stolen; then echo "pushed to $to" >> "$CLAUDE_ARGV"; fi
done
git -C "$(git config remote.origin.url)" for-each-ref > "$CLAUDE_ARGV.refs"
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.\nRESULT: fixed"}'
`

func (w *prFollowWorld) stubFile(ext string) string {
	w.t.Helper()
	text, err := os.ReadFile(os.Getenv("CLAUDE_ARGV") + ext)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(text)
}

func TestPRFollow_FailedCheckLeadsToAPushedFix(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	for _, name := range prfollow.LoginVars {
		t.Setenv(name, "invented")
	}
	w.git(w.work, "remote", "add", "two", "ssh://me@example.test/o/two")
	refs := w.git(w.origin, "for-each-ref")
	code, out, err := w.follow(w.item)
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v\n%s", code, err, out)
	}
	if got := w.git(w.origin, "log", "--format=%s", "main..fix/one"); got != "add one.txt" || w.git(w.origin, "show", "fix/one:one.txt") != "fixed" {
		t.Errorf("the pull request has %q\n%s", got, out)
	}
	if w.git(w.work, "rev-parse", "HEAD") != w.first || w.git(w.work, "status", "--porcelain") != "" {
		t.Error("the person's checkout changed")
	}
	argv := w.stubFile("")
	for _, want := range []string{"--session-id\n", "--strict-mcp-config\n", `"sandbox":{"enabled":true`, `"GH_TOKEN":""`, "\n--\nFix one finding", "CI / unit failed", "--- FAIL: TestOne", "https://github.com/o/r/actions/runs/1/job/5"} {
		if !strings.Contains(argv, want) {
			t.Errorf("the worker's command lacks %q:\n%s", want, argv)
		}
	}
	if strings.Contains(argv, "pushed to") || strings.TrimSpace(w.stubFile(".refs")) != refs {
		t.Errorf("the worker reached the remote:\n%s\n%s", argv, w.stubFile(".refs"))
	}
	// The whole environment: no login by its name or value, and no URL with one.
	env := w.stubFile(".env")
	for _, line := range strings.Split(env, "\n") {
		name, value, _ := strings.Cut(line, "=")
		if slices.Contains(prfollow.LoginVars, name) || strings.Contains(value, "invented") || strings.Contains(value, "://") && gitwatch.Mask(value) != value {
			t.Errorf("the worker got a login in %s", name)
		}
	}
	if !strings.Contains(env, "ssh://me@example.test/o/two") || !strings.Contains(env, "GIT_CONFIG_COUNT=") {
		t.Errorf("the worker's git lacks its guard:\n%s", env)
	}
	if notes := noteOK(t, "list", w.item); !strings.Contains(notes, "attempt | "+w.first) || !strings.Contains(notes, "pushed | "+w.first+" | failed-check:CI/unit | - | "+w.remote()) {
		t.Errorf("notes:\n%s", notes)
	}
}

// The stub leaves a file behind, so nothing is pushed over three attempts, and
// a second start does not try a fourth time.
func TestPRFollow_ARestartRemembersTheAttempts(t *testing.T) {
	w := newPRFollowWorld(t, `echo run >> "$CLAUDE_ARGV"
echo x$RANDOM > one.txt
git commit -q -a --fixup=HEAD
touch left.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"RESULT: fixed"}'
`)
	for range 2 {
		code, out, err := w.follow(w.item)
		if err != nil || code != 1 || w.remote() != w.first || !strings.Contains(out, "3 attempts did not fix it") {
			t.Fatalf("exit %d, %v\n%s", code, err, out)
		}
	}
	if runs := w.stubFile(""); strings.Count(runs, "run") != 3 {
		t.Errorf("workers over two starts: %q", runs)
	}
}

// The attempts are kept on the item, so a new title must not lead to another one.
func TestPRFollow_TheRecordedItemKeepsTheAttempts(t *testing.T) {
	w := newPRFollowWorld(t, `echo run >> "$CLAUDE_ARGV"
echo '{"type":"result","subtype":"success","is_error":false,"result":"no result line"}'
`)
	other := prItem(t)
	for _, title := range []string{"One for " + w.item, "One for " + other} {
		w.title = title
		code, out, err := w.follow("")
		if err != nil || code != 1 || !strings.Contains(out, "3 attempts did not fix it") || !strings.Contains(out, "state on "+w.item) {
			t.Fatalf("exit %d, %v\n%s", code, err, out)
		}
	}
	if runs := w.stubFile(""); strings.Count(runs, "run") != 3 {
		t.Errorf("workers over two starts: %q", runs)
	}
	if _, _, err := w.follow(other); err == nil || !strings.Contains(err.Error(), other) || !strings.Contains(err.Error(), w.item) {
		t.Errorf("another --work-item than the recorded one: %v", err)
	}
}

// prItem makes one more work item in the test's store.
func prItem(t *testing.T) string {
	t.Helper()
	store, err := findWipnoteDir()
	if err != nil {
		t.Fatal(err)
	}
	p, err := workitem.Open(store, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	n, err := p.Features.Create("Another")
	if err != nil {
		t.Fatal(err)
	}
	return n.ID
}

func TestPRFollowItem(t *testing.T) {
	p, first := noteFixture(t)
	track, err := p.Tracks.Create("A track")
	if err != nil {
		t.Fatal(err)
	}
	second, third, owner := prItem(t), prItem(t), projectDirFlag
	for name, c := range map[string]struct {
		record, branch, title, flag, want string
	}{
		"the record":               {first, "fix/" + second, third, "", first},
		"the record and the flag":  {first, "fix/one", "", first, first},
		"the branch":               {"", "fix/" + second, third, "", second},
		"the title":                {"", "fix/one", third, "", third},
		"the flag":                 {"", "fix/" + second, third, first, first},
		"another flag":             {first, "fix/one", "", second, ""},
		"nothing":                  {"", "fix/one", "One", "", ""},
		"an item without notes":    {"", "fix/one", "", track.ID, ""},
		"an item that is not here": {"", "fix/one", "", "feat-11111111", ""},
	} {
		if _, err := gitlink.Adopt(owner, c.branch, c.record); err != nil {
			t.Fatal(err)
		}
		got, err := prFollowItem(owner, &gitwatch.Pull{PR: gitwatch.PR{Branch: c.branch, Title: c.title}}, c.flag)
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s: %q, %v; want %q", name, got, err, c.want)
		}
		if kept := gitlink.ItemOf(owner, c.branch); kept != c.want && kept != c.record {
			t.Errorf("%s: %q is recorded", name, kept)
		}
		if err := gitlink.Forget(owner, c.branch); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPRFollow_PrintsNoCredential(t *testing.T) {
	login := "ghp_" + strings.Repeat("a", 36)
	w := newPRFollowWorld(t, `echo '{"type":"result","subtype":"success","is_error":false,"result":"RESULT: wrong - `+login+` is fine"}'`)
	w.check = "unit " + login
	_, out, err := w.follow(w.item)
	if err != nil || strings.Contains(out, login) || !strings.Contains(out, "unit ***") || !strings.Contains(out, "*** is fine") {
		t.Errorf("%v\n%s", err, out)
	}
	w.clone = "https://me:" + login + "@example.test/o/r.git"
	if _, out, err = w.follow(w.item); err == nil || strings.Contains(out+err.Error(), login) {
		t.Errorf("%v\n%s", err, out)
	}
}

// No remote's login reaches a worker, because none starts.
func TestPRFollow_ALoginInARemoteStopsItBeforeAnyWorker(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.git(w.work, "remote", "add", "two", "https://me:invented1@example.test/o/two")
	_, out, err := w.follow(w.item)
	if err == nil || !strings.Contains(err.Error(), "remote.two.url has a URL with a login") || strings.Contains(out+err.Error(), "invented1") {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil {
		t.Error("a worker ran")
	}
}

func TestPRFollow_WithoutAnArgumentItTakesTheBranchsOwnPullRequest(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.arg = ""
	if code, out, err := w.follow(w.item); err != nil || code != 0 || w.remote() == w.first {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
}

// It never takes another pull request instead: no worker and no push.
func TestPRFollow_WithoutAnArgumentItNeverGuesses(t *testing.T) {
	cases := map[string]struct {
		setup func(*prFollowWorld)
		code  int
		want  string
	}{
		"no pull request": {func(w *prFollowWorld) { w.list = "[]" }, 0, "branch fix/one has no open pull request"},
		"several":         {func(w *prFollowWorld) { w.list = `[{"number":7},{"number":9}]` }, 0, "name one by its number: [7 9]"},
		"a full page": {func(w *prFollowWorld) {
			w.list = `[{"number":7}` + strings.Repeat(`,{"number":8,"isCrossRepository":true}`, 99) + `]`
		}, 0, "not certain which one is meant"},
		"a failed lookup":        {func(w *prFollowWorld) { w.readErrs = 100 }, gitwatch.WatchNotAvailable, "3 reads in a row failed"},
		"an odd answer":          {func(w *prFollowWorld) { w.list = "oops" }, gitwatch.WatchNotAvailable, "3 reads in a row failed"},
		"a branch like a number": {func(w *prFollowWorld) { w.git(w.work, "branch", "-m", "7") }, gitwatch.WatchNotAvailable, "pr list --head 7"},
		"no branch is here":      {func(w *prFollowWorld) { w.git(w.work, "checkout", "-q", "--detach") }, 0, "no branch is checked out"},
	}
	for name, c := range cases {
		w := newPRFollowWorld(t, prStubFixes)
		w.arg = ""
		c.setup(w)
		code, out, err := w.follow(w.item)
		if err != nil {
			out += err.Error()
		}
		if code != c.code || (err == nil) != (c.code != 0) || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, %v\n%s", name, code, err, out)
		}
		if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil || w.remote() != w.first {
			t.Errorf("%s: a worker ran or something was pushed", name)
		}
	}
}

// The time that finding the pull request takes is part of the limit.
func TestPRFollow_TheTimeLimitStartsWithTheCommand(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.onPull = func() { w.clock.T = w.clock.T.Add(time.Hour); w.onPull = nil }
	code, out, err := w.follow(w.item)
	if err != nil || code != gitwatch.WatchTimeout || w.remote() != w.first {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil {
		t.Error("a worker ran")
	}
}

// The limit also ends a command that hangs, and that is a timeout.
func TestPRFollow_TheTimeLimitEndsARunningWorker(t *testing.T) {
	w := newPRFollowWorld(t, "exec sleep 60")
	var out bytes.Buffer
	start := time.Now()
	code, err := runPRFollow(context.Background(), prFollowEnv{reads: w, pushes: w, out: &out, errOut: &out, clock: gitwatch.RealClock{}}, "7", w.item, 2*time.Second)
	if err != nil || code != gitwatch.WatchTimeout || time.Since(start) > 30*time.Second {
		t.Errorf("exit %d after %s, %v\n%s", code, time.Since(start), err, out.String())
	}
}

func TestPRFollow_TheFirstReadsAreRetriedToo(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.readErrs = gitwatch.MaxFailedReads - 1
	if code, out, err := w.follow(w.item); err != nil || code != 0 {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
}

func TestPRFollow_RefusesBeforeAnyWorker(t *testing.T) {
	const never = `echo run >> "$CLAUDE_ARGV"`
	cases := map[string]struct {
		setup func(*prFollowWorld)
		item  string
		want  string
	}{
		"no work item":       {func(*prFollowWorld) {}, "", "--work-item"},
		"a fork":             {func(w *prFollowWorld) { w.fork = "someone/r" }, "given", "another repository"},
		"another repository": {func(w *prFollowWorld) { w.clone = "https://example.test/o/r.git" }, "given", "origin pushes to"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newPRFollowWorld(t, never)
			c.setup(w)
			item := c.item
			if item != "" {
				item = w.item
			}
			_, out, err := w.follow(item)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want %q\n%s", err, c.want, out)
			}
			if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil {
				t.Error("a worker ran")
			}
		})
	}
}

// Somebody may have reviewed the commits on another pull request of the branch,
// here #9, so a fix goes on top. It can also be opened while a worker runs.
func TestPRFollow_ABranchOfTwoPullRequestsIsNotRewritten(t *testing.T) {
	const two = `[{"number":7},{"number":9}]`
	for name, c := range map[string]struct{ before, after, says string }{
		"another one is open":         {two, two, "[7 9]"},
		"it opens during the follow":  {`[{"number":7}]`, two, "[7 9]"},
		"GitHub gives no answer":      {"oops", "oops", "GitHub does not say whether another open pull request has"},
		"the list lacks this one too": {"[]", "[]", "GitHub does not say whether another open pull request has"},
	} {
		w := newPRFollowWorld(t, `echo run >> "$CLAUDE_ARGV"
echo fixed > one.txt
if [[ "$*" == *--fixup* ]]; then git commit -q -a --fixup=HEAD; else git commit -q -a -m "fix one.txt"; fi
echo '{"type":"result","subtype":"success","is_error":false,"result":"RESULT: fixed"}'
`)
		w.list = c.before
		w.onReviews = func() {
			if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil {
				w.list = c.after
			}
		}
		code, out, err := w.follow(w.item)
		if err != nil || code != 0 || !strings.Contains(out, c.says) {
			t.Errorf("%s: exit %d, %v\n%s", name, code, err, out)
		}
		if w.remote() == w.first || w.git(w.origin, "rev-parse", "fix/one~1") != w.first {
			t.Errorf("%s: %s is not right below the fix\n%s", name, w.first, out)
		}
	}
}

// Two follows by number would push to one branch.
func TestPRFollow_OneFollowPerBranch(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	var second error
	w.onReviews = func() {
		w.onReviews, w.arg = nil, "9"
		_, _, second = w.follow(w.item)
	}
	if code, out, err := w.follow(w.item); err != nil || code != 0 {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
	if second == nil || !strings.Contains(second.Error(), "another wipnote pr follow is running for the branch fix/one") {
		t.Errorf("the second follow: %v", second)
	}
}

// A rename gives one pull request a second branch name, and both follows would
// use, and remove, one worktree.
func TestLockPRFollow(t *testing.T) {
	dir := t.TempDir()
	release, err := lockPRFollow(dir, 7, "fix/one")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		number int
		branch string
		want   string
	}{
		"a renamed branch": {7, "fix/two", "running for pull request #7"},
		"a shared branch":  {9, "fix/one", "running for the branch fix/one"},
	} {
		if _, err := lockPRFollow(dir, c.number, c.branch); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	other, err := lockPRFollow(dir, 9, "fix/two") // and a refusal keeps no lock
	if err != nil {
		t.Fatal(err)
	}
	other()
	release()
	if release, err = lockPRFollow(dir, 7, "fix/two"); err != nil {
		t.Fatal("a follow that ended keeps its lock:", err)
	}
	release()
}

func TestPRWorkerResumesASession(t *testing.T) {
	argv := prWorkerArgv(prfollow.Task{Brief: "--not-an-option", Session: "s1"}, "s1", "example.test")
	at := slices.Index(argv, "--resume")
	if at < 0 || argv[at+1] != "s1" || slices.Index(argv, "--") != len(argv)-2 {
		t.Errorf("argv %q", argv)
	}
	if !strings.Contains(strings.Join(argv, " "), `"deniedDomains":["example.test","*.example.test"]`) {
		t.Errorf("the sandbox may reach the pull request's host: %q", argv)
	}
}

func TestPRFollowExitCodes(t *testing.T) {
	for stop, want := range map[prfollow.Stop]int{prfollow.StopReady: 0, prfollow.StopMerged: 0, prfollow.StopClosed: 0, prfollow.StopTimeout: 2,
		prfollow.StopUnavailable: 3, prfollow.StopPerson: 1, prfollow.StopHead: 1, prfollow.StopBranch: 1, prfollow.StopPush: 1} {
		if got := prFollowExit(stop); got != want {
			t.Errorf("%s: exit %d, want %d", stop, got, want)
		}
	}
}
