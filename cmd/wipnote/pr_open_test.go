package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/propen"
	"github.com/shakestzd/wipnote/internal/prready"
)

// The command stops at the draft, and a second command marks it ready.
func TestPROpen_StopsAtTheDraft(t *testing.T) {
	p := newPRProject(t)
	if err := addNote(p.id, "failed", "the author doubts b.go", false); err != nil {
		t.Fatal(err)
	}
	report := "[not blocking] b.go:3 a name\n4. The strongest case: nobody calls it."
	out, err := p.open(report + merge)
	if err != nil || p.state() != "draft" || strings.Contains(p.file("calls"), "pr ready") {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
	for _, want := range []string{report, "Verdict: merge, blocking findings: 0", "wipnote pr ready --base 'main'"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if calls := p.file("calls"); !strings.Contains(calls, "pr create --draft --head=topic --base=main --repo=github.example.test/acme/widgets --title=-x Add one ") {
		t.Errorf("calls:\n%s", calls)
	}
	head := p.git("rev-parse", "HEAD")
	if got := p.git("ls-remote", "origin", "refs/heads/topic"); !strings.HasPrefix(got, head) {
		t.Errorf("origin has %q, want %s", got, head)
	}
	// Codex was asked for a sandbox that cannot write, in a new session. It got
	// the brief and not what the author noted.
	argv, _ := os.ReadFile(p.argvFile)
	if !strings.Contains(string(argv), "--sandbox\nread-only\n") || !strings.Contains(string(argv), "# Principal review brief") ||
		strings.Contains(string(argv), "resume") || strings.Contains(string(argv), "author doubts") {
		t.Errorf("the reviewer ran as:\n%s", argv)
	}
	// The item keeps the verdict and the branch, and no finding text.
	tree, err := prready.ReviewTree(t.Context(), gitwatch.ExecRunner{Dir: p.code}, head)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := propen.FindPass(p.notes(), tree, "main")
	if !ok || rec.Reviewer != "codex" || rec.Commit != head || rec.Number != 7 || strings.Contains(rec.String(), "b.go") {
		t.Errorf("record %+v in notes %q", rec, p.notes())
	}
	if got := gitlink.ItemOf(p.store, "topic"); got != p.id {
		t.Errorf("the store ties topic to %q, want %s", got, p.id)
	}

	if out, err := p.ready(); err != nil || p.state() != "ready" {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
	if out, err := p.ready(); err != nil || !strings.Contains(out, "ready already") || strings.Count(p.file("calls"), "pr ready") != 1 {
		t.Errorf("a second time: err %v\n%s", err, out)
	}
}

func TestPROpen_OnlyACleanMergePasses(t *testing.T) {
	p := newPRProject(t)
	for _, tc := range []struct {
		answer string
		notes  int // records after it: an unclear answer leaves none
	}{
		{oneBlocks, 1}, {"[blocking] b.go:3 loses data" + merge, 1}, {"looks good\nREADY", 1},
		{"VERDICT: do not merge\nBLOCKING FINDINGS: 0", 2},
	} {
		out, err := p.open(tc.answer)
		if err == nil || !strings.Contains(err.Error(), "#7 is a draft (open)") || p.state() != "draft" || len(p.notes()) != tc.notes || !strings.Contains(out, strings.Split(tc.answer, "\n")[0]) {
			t.Fatalf("%q: state %q err %v notes %q\n%s", tc.answer, p.state(), err, p.notes(), out)
		}
		if out, err := p.ready(); err == nil || p.state() != "draft" {
			t.Fatalf("%q: pr ready passed\n%s", tc.answer, out)
		}
	}
	// The pull request is updated and not opened twice, and no note holds a finding.
	calls := p.file("calls")
	if strings.Count(calls, "pr create") != 1 || strings.Count(calls, "pr edit 7 ") != 3 || strings.Contains(calls, "pr ready") {
		t.Errorf("calls:\n%s", calls)
	}
	if strings.Contains(strings.Join(p.notes(), ""), "loses data") {
		t.Errorf("notes %q", p.notes())
	}
}

// A pull request that is ready stays ready while its new commit has no review.
func TestPROpen_AReadyPullRequestStaysReady(t *testing.T) {
	p := newPRProject(t)
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ready(); err != nil {
		t.Fatal(err)
	}
	p.amend("b.go", "package a\n\nvar one = 2\n")
	head := p.git("rev-parse", "HEAD")
	for _, tc := range []struct{ answer, exit string }{{"no verdict", "0"}, {"", "3"}, {oneBlocks, "0"}} {
		t.Setenv("STUB_EXIT", tc.exit)
		out, err := p.open(tc.answer)
		if err == nil || !strings.Contains(err.Error(), "#7 is ready (open) at commit "+head) || strings.Contains(out+err.Error(), "a draft") {
			t.Errorf("%q: err %v\n%s", tc.answer, err, out)
		}
	}
	if p.state() != "ready" || strings.Contains(p.file("calls"), "--undo") {
		t.Errorf("state %q, want ready\n%s", p.state(), p.file("calls"))
	}
}

// A review is for one exact tree and base.
func TestPROpen_TheReviewIsForOneTree(t *testing.T) {
	p := newPRProject(t)
	if _, err := p.open("the first report" + merge); err != nil {
		t.Fatal(err)
	}
	// Another commit with the same files keeps it, and the report is shown again.
	p.git("commit", "-q", "--amend", "-m", "feat: add one more")
	out, err := p.open(oneBlocks)
	if err != nil || !strings.Contains(out, "reviewed already") || !strings.Contains(out, "the first report") || len(p.notes()) != 1 {
		t.Fatalf("a fold with no change asked for a new review: err %v notes %d\n%s", err, len(p.notes()), out)
	}
	if out, err := p.ready(); err != nil {
		t.Fatalf("pr ready after a fold with no change: %v\n%s", err, out)
	}

	// A rebase onto a changed base needs a new one, though the patch is the same.
	p.git("switch", "-q", "main")
	p.write("other.go", "package a\n")
	p.git("commit", "-q", "-m", "other work")
	p.git("push", "-q", "origin", "main")
	p.git("switch", "-q", "topic")
	p.git("rebase", "-q", "main")
	if _, err := p.open(oneBlocks); err == nil || len(p.notes()) != 2 {
		t.Fatalf("a rebase onto new code kept the review: err %v notes %d", err, len(p.notes()))
	}
}

func TestPRReady_ReviewSurvivesStoreCommit(t *testing.T) {
	p := newPRProject(t)
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(p.code, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.write(".wipnote/review.html", p.notes()[0])
	p.git("commit", "-q", "-m", "record review")
	p.git("push", "-q", "origin", "topic")
	if out, err := p.ready(); err != nil || p.state() != "ready" {
		t.Fatalf("store commit lost the review: %v\n%s", err, out)
	}
	p.write("b.go", "package a\n\nvar one = 2\n")
	p.git("commit", "-q", "-m", "change one")
	p.git("push", "-q", "origin", "topic")
	if out, err := p.ready(); err == nil || !strings.Contains(err.Error(), "no review") {
		t.Fatalf("code change kept the review: %v\n%s", err, out)
	}
}

// pr ready looks at the commit that GitHub has, not at the checkout.
func TestPRReady_ReadsTheHeadFromGitHub(t *testing.T) {
	p := newPRProject(t)
	if out, err := p.ready(); err == nil || !strings.Contains(err.Error(), "no work item owns topic") {
		t.Fatalf("before any review: %v\n%s", err, out)
	}
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	reviewed := p.git("rev-parse", "HEAD")
	p.git("commit", "-q", "--allow-empty", "-m", "x")
	p.write("c.go", "package a\n")
	p.git("commit", "-q", "-m", "feat: add c")
	p.git("push", "-q", "origin", "topic")
	p.git("reset", "-q", "--hard", reviewed)
	if out, err := p.ready(); err == nil || p.state() != "draft" || !strings.Contains(err.Error(), "no review") {
		t.Fatalf("an unreviewed head was marked ready: %v\n%s", err, out)
	}
	p.git("push", "-q", "-f", "origin", reviewed+":refs/heads/topic")

	// Another base is another pull request.
	if err := os.WriteFile(filepath.Join(p.gh, "base"), []byte("release"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, run := range []func() (string, error){func() (string, error) { return p.ready() }, func() (string, error) { return p.open(merge) }} {
		before := strings.Count(p.file("calls"), "pr edit")
		if _, err := run(); err == nil || !strings.Contains(err.Error(), "#7 of topic merges into release") || strings.Count(p.file("calls"), "pr edit") != before {
			t.Fatalf("err %v, want a refusal that names #7", err)
		}
	}
	if _, err := p.ready("--base", "release"); err == nil || !strings.Contains(err.Error(), "no review") {
		t.Fatalf("a review for main counted for release: %v", err)
	}
	if err := os.WriteFile(filepath.Join(p.gh, "base"), []byte("main"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A push that arrives while the pull request is marked ready.
	race := `git --git-dir="$FAKE_ORIGIN" update-ref refs/heads/topic main`
	if err := os.WriteFile(filepath.Join(p.gh, "after-ready"), []byte(race), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := p.ready(); err == nil || p.state() != "draft" || !strings.Contains(err.Error(), "back to draft") {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
}

// A record that lacks its pull request's URL is no review.
func TestPRReady_RefusesARecordWithoutAURL(t *testing.T) {
	p := newPRProject(t)
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	const url = `"url":"https://github.com/acme/widgets/pull/7",`
	note := strings.Replace(p.notes()[0], url, "", 1)
	if note == p.notes()[0] {
		t.Fatalf("the record %q has no %s", note, url)
	}
	if err := addNote(p.id, "verified", note, false); err != nil {
		t.Fatal(err)
	}
	if out, err := p.ready(); err == nil || p.state() != "draft" || !strings.Contains(err.Error(), "no review") {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
}

// git shows the replacement of a commit, and GitHub has the original.
func TestPRReady_ReadsTheOriginalOfAReplacedCommit(t *testing.T) {
	p := newPRProject(t)
	if _, err := p.open(merge); err != nil {
		t.Fatal(err)
	}
	reviewed := p.git("rev-parse", "HEAD")
	p.amend("b.go", "package a\n\nvar one = 2\n")
	p.git("push", "-q", "-f", "origin", "topic")
	p.git("replace", "HEAD", reviewed)
	if out, err := p.ready(); err == nil || p.state() != "draft" || !strings.Contains(err.Error(), "no review") {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
}

// The recorded owner of a branch keeps the review, whatever item is active.
func TestPROpen_TheOwnerOfTheBranchKeepsTheReview(t *testing.T) {
	p := newPRProject(t)
	first := p.id
	if _, err := gitlink.Adopt(p.store, "topic", first); err != nil {
		t.Fatal(err)
	}
	p.claim() // another item is active now
	out, err := p.open(merge)
	if err != nil || !strings.Contains(out, "belongs to "+first) || len(p.notes()) != 0 {
		t.Fatalf("err %v notes of the active item %q\n%s", err, p.notes(), out)
	}
	p.id = first
	if len(p.notes()) != 1 {
		t.Errorf("the owner has the notes %q", p.notes())
	}
	if _, err := p.ready(); err != nil {
		t.Error(err)
	}
}

// Without an item, or with a store that fails, nothing becomes public.
func TestPROpen_StopsWhenTheReviewCannotBeKept(t *testing.T) {
	for name, tc := range map[string]struct {
		spoil func(prProject)
		want  string
	}{
		"no item": {func(p prProject) { p.t.Setenv("WIPNOTE_SESSION_ID", "another-session") }, "no work item owns"},
		"a broken branch record": {func(p prProject) {
			if err := os.WriteFile(filepath.Join(p.store, ".wipnote", gitlink.FileName), []byte("{"), 0o644); err != nil {
				p.t.Fatal(err)
			}
		}, gitlink.FileName},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPRProject(t)
			tc.spoil(p)
			_, err := p.open(merge)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(p.file("calls"), "pr create") || p.git("ls-remote", "origin", "refs/heads/topic") != "" {
				t.Fatalf("err %v calls %s", err, p.file("calls"))
			}
		})
	}
}

// A verdict that the item could not take is no verdict.
func TestPROpen_ALostNoteIsNoReview(t *testing.T) {
	p := newPRProject(t)
	answer := filepath.Join(t.TempDir(), "codex")
	// The reviewer runs, and meanwhile the item is gone. wipnote's hooks are off
	// in it: they would hand it the author's item and notes.
	script := "#!/bin/sh\n[ \"$WIPNOTE_HEADLESS\" = 1 ] || exit 9\nrm -f '" + filepath.Join(p.store, ".wipnote", "features", p.id+".html") + "'\n" +
		`while [ $# -gt 0 ]; do case "$1" in -o|--output-last-message) printf 'VERDICT: merge\nBLOCKING FINDINGS: 0' > "$2";; esac; shift; done` + "\n"
	if err := os.WriteFile(answer, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(answer)+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := p.open("")
	if err == nil || !strings.Contains(err.Error(), "is not kept on") || p.state() != "draft" {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
}

// A reviewer that writes to the files it judged gives no verdict.
func TestPROpen_AReviewerThatWritesDoesNotCount(t *testing.T) {
	p := newPRProject(t)
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'package z' > '" + filepath.Join(p.code, "b.go") + "'\n" + `printf 'VERDICT: merge\nBLOCKING FINDINGS: 0\n'` + "\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := p.open("", "--reviewer", "agy")
	if err == nil || !strings.Contains(err.Error(), "changed during the review") || len(p.notes()) != 0 {
		t.Fatalf("err %v notes %q\n%s", err, p.notes(), out)
	}
}

func TestPROpen_FindingsStopBeforeAnyPush(t *testing.T) {
	p := newPRProject(t)
	p.write("c.go", "// feat-11111111\n")
	p.git("commit", "-q", "-m", "fixup! feat: add one")
	for _, extra := range [][]string{nil, {"--check"}} {
		out, err := p.open(merge, extra...)
		if err == nil || !strings.Contains(out, "[item-id] c.go:1") || !strings.Contains(out, "[fix-commit]") || !strings.Contains(out, "fix: ") {
			t.Fatalf("%v: err %v\n%s", extra, err, out)
		}
	}
	if calls := strings.TrimSpace(p.file("calls")); strings.Count(calls, "\n") != 1 || strings.Count(calls, "api repos/acme/widgets/commits/") != 2 ||
		p.git("ls-remote", "origin", "refs/heads/topic") != "" {
		t.Errorf("want one read for each run and nothing else on GitHub: %s", calls)
	}

	// The person passes both rules, and the reviewers of the change see it.
	out, err := p.open(merge, "--override", "item-id=an invented id", "--override", "fix-commit=kept apart")
	if err != nil || !strings.Contains(out, "overridden") {
		t.Fatalf("err %v\n%s", err, out)
	}
	if body := p.file("body"); !strings.Contains(body, "- item-id: an invented id\n") || !strings.Contains(body, "- fix-commit: kept apart\n") {
		t.Errorf("the description hides the override:\n%s", body)
	}
}

// An error can quote the branch name before any rule reads it.
func TestPROpen_AnErrorShowsNoCredential(t *testing.T) {
	leaked := "AKIA" + "ABCDEFGHIJKLMNOP"
	p := newPRProject(t)
	p.git("switch", "-q", "-c", "x/"+leaked, "main")
	for name, run := range map[string]func() (string, error){
		"open":  func() (string, error) { return p.open(merge) },
		"ready": func() (string, error) { return p.ready() },
	} {
		out, err := run()
		if err == nil || !strings.Contains(err.Error(), "x/***") || strings.Contains(out+err.Error(), leaked) {
			t.Errorf("%s: err %v\n%s", name, err, out)
		}
	}
}

// Every rule can quote a name or a text of the branch, so the whole output is
// free of credentials, for findings that are open and overridden.
func TestPROpen_PrintsNoCredential(t *testing.T) {
	leaked := "AKIA" + "ABCDEFGHIJKLMNOP"
	p := newPRProject(t)
	p.git("branch", "-m", "x/"+leaked)
	for i := range 2 {
		p.write(leaked+".go", strings.Repeat("// a\n", i+1))
		p.write(leaked+".changelog.md", "")
		p.git("commit", "-q", "-m", "add "+leaked)
	}
	p.git("branch", "y/"+leaked, "HEAD^")
	p.git("commit", "-q", "--allow-empty", "-m", "fixup! "+leaked)
	args := []string{"--check"}
	for _, rule := range []string{"", "fix-commit", "file-twice", "stacked-branch", "credential"} {
		if rule != "" {
			args = append(args, "--override", rule+"=because "+leaked)
		}
		out, err := p.open(merge, args...)
		for _, want := range []string{"[fix-commit]", "[file-twice]", "[stacked-branch]", "[credential]", "***"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: the output lacks %s:\n%s", args, want, out)
			}
		}
		if strings.Contains(out, leaked) || err != nil && strings.Contains(err.Error(), leaked) {
			t.Errorf("%v: a credential is printed: %v\n%s", args, err, out)
		}
	}
}

// A notice fails nothing. The reviewer gets it with the change and not in the
// prompt.
func TestPROpen_ANoticeGoesToTheReviewer(t *testing.T) {
	p := newPRProject(t)
	p.write("c.go", "// /home/"+"somebody/x\n// pass"+"word=hunter2\n")
	p.git("commit", "-q", "-m", "feat: add c")
	const want = "c.go - [home-path] line 1; [credential] line 2"
	out, err := p.open(merge, "--check")
	if err != nil || strings.Count(out, "notice: ") != 1 || !strings.Contains(out, "notice: "+want+"\n") ||
		strings.Contains(out, "hunter2") {
		t.Fatalf("err %v\n%s", err, out)
	}
	bin, seen := t.TempDir(), filepath.Join(t.TempDir(), "seen")
	script := "#!/bin/sh\ncp \"$TMPDIR\"/wipnote-review-*/change.txt '" + seen + "'\n" +
		`printf 'VERDICT: merge\nBLOCKING FINDINGS: 0\n'` + "\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := p.open("", "--reviewer", "agy"); err != nil {
		t.Fatalf("err %v\n%s", err, out)
	}
	if data, err := os.ReadFile(seen); err != nil || !strings.Contains(string(data), "NOTICES\n"+want) {
		t.Errorf("err %v; the reviewer got\n%s", err, data)
	}
}

func TestPROpen_CheckOnlyRunsTheChecks(t *testing.T) {
	p := newPRProject(t)
	if out, err := p.open(merge, "--check"); err != nil {
		t.Fatalf("err %v\n%s", err, out)
	}
	if p.file("calls") != "" || p.git("ls-remote", "origin", "refs/heads/topic") != "" || len(p.notes()) != 0 {
		t.Error("--check did more than check")
	}
}

// A reviewer that fails gives way to the next one, the author's own last.
func TestPROpen_TriesTheNextReviewer(t *testing.T) {
	p := newPRProject(t)
	t.Setenv("STUB_BWRAP_EXIT", "1") // Codex has no working sandbox here
	t.Setenv("STUB_BWRAP_OUT", "bwrap: No permissions to create new namespace")
	probeAsLinux(t)
	out, err := p.open(merge)
	if err != nil || !strings.Contains(p.notes()[0], `"reviewer":"agy"`) {
		t.Fatalf("err %v notes %q\n%s", err, p.notes(), out)
	}
}

// --reviewer picks the author's own harness too, and Claude's answer is read
// from its event stream.
func TestPROpen_NamedReviewer(t *testing.T) {
	p := newPRProject(t)
	events := filepath.Join(t.TempDir(), "events")
	if err := os.WriteFile(events, []byte(`{"type":"result","subtype":"success","result":"fine\nVERDICT: merge\nBLOCKING FINDINGS: 0"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_STDOUT", events)
	out, err := p.open("", "--reviewer", "claude")
	if err != nil || p.state() != "draft" || !strings.Contains(p.notes()[0], `"reviewer":"claude"`) {
		t.Fatalf("state %q err %v\n%s", p.state(), err, out)
	}
}

func TestPROpen_NoReviewerFinishes(t *testing.T) {
	p := newPRProject(t)
	t.Setenv("STUB_EXIT", "3")
	out, err := p.open(merge)
	if err == nil || p.state() != "draft" || len(p.notes()) != 0 {
		t.Fatalf("state %q err %v notes %q\n%s", p.state(), err, p.notes(), out)
	}
}

func TestPROpen_RefusesUncommittedChanges(t *testing.T) {
	p := newPRProject(t)
	p.write("b.go", "package a\n\nvar one = 3\n")
	if _, err := p.open(merge); err == nil || !strings.Contains(err.Error(), "b.go") || p.file("calls") != "" {
		t.Fatalf("err %v calls %q", err, p.file("calls"))
	}
}
