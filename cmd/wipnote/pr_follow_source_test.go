package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prfollow"
)

// recordedGH answers gh with recorded output, by a part of the command that no
// other command has. A page that follows is named by its cursor alone.
type recordedGH map[string]string

func (g recordedGH) Run(_ context.Context, _ string, args ...string) ([]byte, []byte, int, error) {
	line := strings.Join(args, " ")
	if _, cursor, next := strings.Cut(line, " after="); next {
		line = "after=" + cursor
	}
	for part, answer := range g {
		if strings.Contains(line, part) && answer != "" {
			return []byte(answer), nil, 0, nil
		}
	}
	return nil, []byte("no recorded answer to gh " + line), 1, nil
}

// recordedHead is the head commit in the recorded answers.
var recordedHead = strings.Repeat("2", 40)

func ghPage(list, nodes string) string {
	return `{"data":{"repository":{"pullRequest":{"` + list + `":{"pageInfo":{"hasNextPage":false},"nodes":[` + nodes + `]}}}}}`
}

// needsAnswers are gitwatch's recorded answers about #42: a conflict, two
// failed checks, a thread by the owner and one by somebody without access.
func needsAnswers(t *testing.T) recordedGH {
	t.Helper()
	file := func(name string) string {
		text, err := os.ReadFile(filepath.Join("..", "..", "internal", "gitwatch", "testdata", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	return recordedGH{
		"pr view 42 --json number,":        `{"number":42,"title":"Add thing","headRefName":"feat/x","baseRefName":"main","state":"OPEN","url":"https://github.com/acme/widgets/pull/42"}`,
		"pr view 42 --json headRefOid":     `{"headRefOid":"` + recordedHead + `"}`,
		"api repos/acme/widgets/pulls/42":  `{"title":"Add thing","state":"open","html_url":"https://github.com/acme/widgets/pull/42","head":{"ref":"feat/x","sha":"` + recordedHead + `","repo":{"full_name":"acme/widgets"}},"base":{"ref":"main","repo":{"full_name":"acme/widgets","clone_url":"https://github.com/acme/widgets.git","default_branch":"trunk"}}}`,
		"pr list --head feat/x ":           `[{"number":42}]`,
		"statusCheckRollup":                file("graphql_needs_checks"),
		"after=K1":                         file("graphql_needs_checks_page2"),
		"reviewThreads(first":              file("graphql_needs_threads"),
		"after=T1":                         file("graphql_needs_threads_page2"),
		"after=C1":                         file("graphql_needs_comments_page2"),
		"reviews(first":                    ghPage("reviews", ""),
		"run view --job 77 --log-failed":   "unit\tRun\t--- FAIL: TestX\n",
		"collaborators/mallory/permission": `{"permission":"read"}`,
	}
}

// readRecorded reads #42 through the gate, so it also shows that the gate lets
// each read of a list through.
func readRecorded(answers recordedGH) (prfollow.PullRequest, []gitwatch.Finding, error) {
	s := &prSource{runner: &prfollow.Gate{Reads: answers}, number: 42}
	return s.Read(context.Background())
}

func TestPRSource_ReadsWhatPRNeedsLists(t *testing.T) {
	pr, findings, err := readRecorded(needsAnswers(t))
	want := prfollow.PullRequest{Number: 42, State: "OPEN", Branch: "feat/x", Base: "main", Default: "trunk", Head: recordedHead, Pending: 1, Complete: true}
	if err != nil || pr != want {
		t.Fatalf("%+v, %v\nwant %+v", pr, err, want)
	}
	needs, err := gitwatch.BuildNeeds(context.Background(), needsAnswers(t), "42")
	if err != nil || len(findings) != 5 || !slices.Equal(findings, needs.Findings) {
		t.Errorf("findings %+v, %v", findings, err)
	}
	for _, f := range findings { // only the finding itself says whom to trust
		if f.Trusted != (f.Author != "mallory") {
			t.Errorf("trust in %+v", f)
		}
	}
}

// A part that is missing and a commit that moved are no empty list.
func TestPRSource_SaysWhenTheListIsNotWhole(t *testing.T) {
	other := strings.Repeat("3", 40)
	for name, c := range map[string]struct {
		part, old, new string // the edit of one recorded answer; no old: no answer
		note           string
	}{
		"the merge state is being computed": {"after=K1", `"mergeable":"CONFLICTING","mergeStateStatus":"DIRTY"`, `"mergeable":"UNKNOWN","mergeStateStatus":"UNKNOWN"`, "still computing"},
		"a page of checks is missing":       {"after=K1", "", "", "merge state and checks"},
		"the threads are missing":           {"reviewThreads(first", "", "", "review threads"},
		"GitHub sent a part and an error":   {"after=T1", `{"data"`, `{"errors":[{"message":"timed out"}],"data"`, "timed out"},
		"a push during the list":            {"pr view 42 --json headRefOid", recordedHead, other, "somebody pushed"},
		"a push right after the list":       {"pulls/42", recordedHead, other, "moved during the read"},
		"another base branch":               {"pulls/42", `"base":{"ref":"main"`, `"base":{"ref":"release"`, "moved during the read"},
	} {
		answers := needsAnswers(t)
		if c.old == "" {
			answers[c.part] = ""
		}
		for part, text := range answers {
			if strings.Contains(part, c.part) && c.old != "" {
				if answers[part] = strings.ReplaceAll(text, c.old, c.new); answers[part] == text {
					t.Fatalf("%s: the answer has no %q", name, c.old)
				}
			}
		}
		if pr, _, err := readRecorded(answers); err != nil || pr.Complete || !strings.Contains(pr.Notes, c.note) {
			t.Errorf("%s: complete %v, notes %q, %v", name, pr.Complete, pr.Notes, err)
		}
	}
}

func TestPRSource_AFailedReadIsAnError(t *testing.T) {
	for _, part := range []string{"pr view 42 --json number,", "api repos/acme/widgets/pulls/42", "reviews(first"} {
		answers := needsAnswers(t)
		answers[part] = ""
		if _, _, err := readRecorded(answers); err == nil {
			t.Errorf("no answer to %q must be an error", part)
		}
	}
}

// The other reads can fail for good then, and the follow has to end as closed.
func TestPRSource_AClosedPullRequestNeedsNoOtherRead(t *testing.T) {
	for _, state := range []string{"MERGED", "CLOSED"} {
		answers := recordedGH{"pr view 42 --json number,": strings.Replace(needsAnswers(t)["pr view 42 --json number,"], "OPEN", state, 1)}
		if pr, _, err := readRecorded(answers); err != nil || pr.Number != 42 || pr.State != state {
			t.Errorf("%s: %+v, %v", state, pr, err)
		}
	}
}

// failingList fails the first lookups of the branch's pull requests.
type failingList struct {
	recordedGH
	fails int
}

func (g *failingList) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if slices.Contains(args, "list") && g.fails > 0 {
		g.fails--
		return nil, []byte("HTTP 502"), 1, nil
	}
	return g.recordedGH.Run(ctx, name, args...)
}

// One bad answer right before a push would throw a good fold away.
func TestPRSource_AFailedLookupOfTheBranchIsTriedAgain(t *testing.T) {
	for fails, keep := range map[int]bool{gitwatch.MaxFailedReads - 1: false, gitwatch.MaxFailedReads: true} {
		s := &prSource{runner: &failingList{needsAnswers(t), fails}, number: 42}
		pr, _, err := s.Read(context.Background())
		if err != nil || !pr.Complete || (pr.Keep != "") != keep || strings.Contains(pr.Notes, "HTTP 502") != keep {
			t.Errorf("%d failures: %+v, %v", fails, pr, err)
		}
	}
}

func TestPRSource_AReviewByAPersonStays(t *testing.T) {
	answers := needsAnswers(t)
	s := &prSource{runner: answers, number: 42}
	for i, reviews := range []string{`{"author":{"__typename":"Bot","login":"b"}}`, `{"author":{"__typename":"User","login":"u"}}`, ""} {
		answers["reviews(first"] = ghPage("reviews", reviews)
		if pr, _, err := s.Read(context.Background()); err != nil || (pr.Keep != "") != (i > 0) {
			t.Errorf("read %d: keep %q, %v", i, pr.Keep, err)
		}
	}
}

// All checks passed, and GitHub does not say yet whether the branch conflicts.
func TestPRFollow_IsNotReadyOnAnIncompleteList(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.failing = func() bool { return false }
	w.merge = "UNKNOWN"
	code, out, err := w.follow(w.item)
	if err != nil || code != gitwatch.WatchTimeout || !strings.Contains(out, "still computing the merge state") {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
	reads := 0
	w.onPull = func() {
		if reads++; reads > 2*gitwatch.MaxFailedReads {
			w.merge = "CLEAN"
		}
	}
	if code, out, err = w.follow(w.item); err != nil || code != 0 || reads <= 2*gitwatch.MaxFailedReads {
		t.Errorf("exit %d after %d reads, %v\n%s", code, reads, err, out)
	}
}

func TestPRFollow_OnlyATrustedThreadStartsAWorker(t *testing.T) {
	const thread = `{"id":"T1","path":"one.txt","line":1,"comments":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"C1","url":"https://github.com/o/r/pull/7#r1","body":"Fix the text.","author":{"__typename":"User","login":"%s"}}]}}`
	for login, trusted := range map[string]bool{"o": true, "x": false} {
		w := newPRFollowWorld(t, prStubFixes)
		w.failing = func() bool { return false }
		w.threads = fmt.Sprintf(thread, login)
		code, out, err := w.follow(w.item)
		if err != nil || code != 1 || (w.remote() != w.first) != trusted {
			t.Errorf("a thread by %s: exit %d, %v\n%s", login, code, err, out)
		}
		_, err = os.Stat(os.Getenv("CLAUDE_ARGV"))
		if (err == nil) != trusted || trusted && !strings.Contains(w.stubFile(""), "Fix the text.") {
			t.Errorf("a thread by %s: worker %v", login, err)
		}
	}
}

// All was green when the list was read, and a push came before the read ended.
// Nobody looked at that head, so no worker may start on it.
func TestPRFollow_IsNotReadyAfterAPushDuringTheReviewerLookup(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.failing = func() bool { return w.remote() != w.first }
	w.onReviews = func() {
		w.onReviews = nil
		w.commit("theirs.txt")
		w.git(w.work, "push", "-q", "origin", "fix/one")
	}
	code, out, err := w.follow(w.item)
	if err != nil || code != 1 || !strings.Contains(out, string(prfollow.StopHead)) || w.remote() != w.git(w.work, "rev-parse", "HEAD") {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil {
		t.Error("a worker ran")
	}
}

// On GitHub Enterprise each gh api call names the host, and the gate must know it.
func TestPRSource_ReadsFromGitHubEnterprise(t *testing.T) {
	const host = "ghe.example.test"
	answers := needsAnswers(t)
	for part, text := range answers {
		answers[part] = strings.ReplaceAll(text, "github.com", host)
	}
	gate := &prfollow.Gate{Reads: answers}
	gate.From("https://" + host + "/acme/widgets/pull/42")
	pr, findings, err := (&prSource{runner: gate, number: 42}).Read(context.Background())
	if err != nil || !pr.Complete || pr.Notes != "" || len(findings) != 5 || !strings.Contains(findings[2].Text, "--- FAIL: TestX") {
		t.Errorf("%+v, %d findings, %v", pr, len(findings), err)
	}
}

func TestPRFollow_OnGitHubEnterprise(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	w.host = "ghe.example.test"
	if code, out, err := w.follow(w.item); err != nil || code != 0 || w.remote() == w.first {
		t.Errorf("exit %d, %v\n%s", code, err, out)
	}
	for _, call := range w.api {
		if !strings.Contains(call, " --hostname ghe.example.test") {
			t.Errorf("a call to another host: %.80s", call)
		}
	}
}
