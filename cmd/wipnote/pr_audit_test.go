package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPRAuditFlagsUnattributedCommit(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("add a helper", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemUnattributed) {
		t.Fatalf("want an unattributed problem, got %+v", a.Problems)
	}
}

func TestPRAuditFlagsCommitNamingTwoItems(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: shared change\n\nRefs: feat-bbbbbbbb", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemMultiItem) {
		t.Fatalf("want a multi-item problem, got %+v", a.Problems)
	}
	if hasProblem(a, prProblemUnattributed) {
		t.Fatalf("a commit naming two items is not unattributed: %+v", a.Problems)
	}
}

func TestPRAuditFlagsFixupAndWipSubjects(t *testing.T) {
	for _, subject := range []string{
		"fixup! feat-aaaaaaaa: add a",
		"squash! feat-aaaaaaaa: add a",
		"amend! feat-aaaaaaaa: add a",
		"wip",
		"WIP feat-aaaaaaaa half done",
	} {
		t.Run(subject, func(t *testing.T) {
			r := newPRTestRepo(t)
			r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
			r.commit(subject, map[string]string{"a.go": "a2\n"})
			a, err := buildPRAudit(r.dir, "main", nil)
			if err != nil {
				t.Fatal(err)
			}
			if !hasProblem(a, prProblemFixupSubject) {
				t.Fatalf("want a fixup-subject problem for %q, got %+v", subject, a.Problems)
			}
		})
	}
}

func TestPRAuditFlagsItemSpreadOverCommits(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-aaaaaaaa: extend a", map[string]string{"a.go": "a2\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemSplitItem) {
		t.Fatalf("want a split-item problem, got %+v", a.Problems)
	}
	if fix := problemFix(a, prProblemSplitItem); !strings.Contains(fix, "wipnote pr tidy") {
		t.Fatalf("split-item fix = %q, want it to name wipnote pr tidy", fix)
	}
}

func TestPRAuditFlagsMergeCommit(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.git("checkout", "-q", "-b", "side", "main")
	r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
	r.git("checkout", "-q", "feature")
	r.git("merge", "-q", "--no-ff", "--no-edit", "side")
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemMergeCommit) {
		t.Fatalf("want a merge-commit problem, got %+v", a.Problems)
	}
}

func TestPRAuditFlagsUncommittedAndUntrackedChanges(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.write(map[string]string{"new.go": "untracked\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemDirtyTree) {
		t.Fatalf("want a dirty-tree problem, got %+v", a.Problems)
	}
}

func TestPRAuditFlagsMissingReview(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemNoReview) {
		t.Fatalf("want a no-review problem, got %+v", a.Problems)
	}
	if a.ReviewState != "none" {
		t.Fatalf("ReviewState = %q, want none", a.ReviewState)
	}
	if fix := problemFix(a, prProblemNoReview); !strings.Contains(fix, "wipnote pr reviewed") {
		t.Fatalf("no-review fix = %q, want it to name wipnote pr reviewed", fix)
	}
}

// cleanReviewedAudit builds a branch with one commit per item and a review
// recorded for its tree, and audits it.
func cleanReviewedAudit(t *testing.T) *prAudit {
	t.Helper()
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "one\ntwo\n"})
	r.commit("fix crash\n\nFixes: bug-cccccccc", map[string]string{"c.go": "c\n", "README.md": "changed\n"})
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev", Findings: 2, Fixed: 2}); err != nil {
		t.Fatal(err)
	}
	a, err := buildPRAudit(r.dir, "main", fakePRStore{prItemA: {Title: "Add the a helper"}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPRAuditCleanBranchHasNoProblems(t *testing.T) {
	a := cleanReviewedAudit(t)
	if len(a.Problems) != 0 {
		t.Fatalf("want no problems, got %+v", a.Problems)
	}
	if !strings.HasPrefix(a.Verdict, "ready") {
		t.Fatalf("Verdict = %q, want it to start with ready", a.Verdict)
	}
	if prAuditGateError(a, true) != nil {
		t.Fatal("--gate must pass with no problems")
	}
}

func TestPRAuditRowsForCommitsItemsAndFiles(t *testing.T) {
	a := cleanReviewedAudit(t)

	// Commit rows: ids from the subject and from a Fixes: trailer, line counts.
	if len(a.Commits) != 2 {
		t.Fatalf("want 2 commit rows, got %d", len(a.Commits))
	}
	first := a.Commits[0]
	if first.Subject != "feat-aaaaaaaa: add a" || len(first.IDs) != 1 || first.IDs[0] != prItemA {
		t.Fatalf("first commit row = %+v", first)
	}
	if first.Added != 2 || first.Removed != 0 || len(first.Files) != 1 {
		t.Fatalf("first commit counts = +%d -%d files %v, want +2 -0 one file", first.Added, first.Removed, first.Files)
	}
	if got := a.Commits[1].IDs; len(got) != 1 || got[0] != prItemC {
		t.Fatalf("second commit ids = %v, want [%s]", got, prItemC)
	}

	// Item rows carry the store title.
	if len(a.Items) != 2 || a.Items[0].ID != prItemA || a.Items[0].Title != "Add the a helper" {
		t.Fatalf("item rows = %+v", a.Items)
	}

	// File rows map each changed file to its items.
	files := map[string][]string{}
	for _, f := range a.Files {
		files[f.Path] = f.Items
	}
	if got := files["README.md"]; len(got) != 1 || got[0] != prItemC {
		t.Fatalf("README.md items = %v, want [%s]", got, prItemC)
	}
	if len(a.Files) != 3 {
		t.Fatalf("want 3 changed files, got %+v", a.Files)
	}
}

func TestPRAuditGateErrorOnlyWithGateFlag(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("add a helper", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if prAuditGateError(a, false) != nil {
		t.Fatal("without --gate the audit must exit 0")
	}
	if prAuditGateError(a, true) == nil {
		t.Fatal("with --gate a listed problem must fail")
	}
}

func TestPRAuditTextAndJSONOutput(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("add a helper", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	var text bytes.Buffer
	writePRAudit(&text, a)
	for _, want := range []string{"add a helper", "a.go", "Verdict:", "wipnote pr reviewed"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text output lacks %q:\n%s", want, text.String())
		}
	}
	var js bytes.Buffer
	if err := writePRAuditJSON(&js, a); err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(js.Bytes(), &decoded); err != nil {
		t.Fatalf("json output does not parse: %v", err)
	}
	for _, key := range []string{"commits", "items", "files", "problems", "verdict"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("json output lacks %q", key)
		}
	}
}

func TestPRDefaultBaseFallsBackToMain(t *testing.T) {
	r := newPRTestRepo(t)
	if got := resolvePRBase(r.dir, ""); got != "main" {
		t.Fatalf("resolvePRBase = %q, want main", got)
	}
	r.git("branch", "-m", "main", "trunk")
	r.git("remote", "add", "origin", r.dir)
	r.git("update-ref", "refs/remotes/origin/trunk", "trunk")
	r.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := resolvePRBase(r.dir, ""); got != "trunk" {
		t.Fatalf("resolvePRBase with origin/HEAD = %q, want trunk", got)
	}
}
