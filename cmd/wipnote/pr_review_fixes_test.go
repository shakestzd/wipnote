package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests hold the findings of the adversarial review of the pr commands
// (feat-a2deb179). Each one failed before its fix.

func prHasProblem(a *prAudit, kind string) bool {
	for _, p := range a.Problems {
		if p.Kind == kind {
			return true
		}
	}
	return false
}

func prTidyOK(t *testing.T, r *prTestRepo) {
	t.Helper()
	tree := r.headTree()
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if r.headTree() != tree {
		t.Fatal("tidy changed the tree")
	}
}

// `git commit --fixup` writes no body. A fixup of a commit that names its
// item only in a Refs trailer belongs to that item and folds into it.
func TestPRFixupOfTrailerOnlyTargetIsAttributedAndFolds(t *testing.T) {
	r := newPRTestRepo(t)
	c1 := r.commit("add helper\nfor parser\n\nRefs: "+prItemA, map[string]string{"a.go": "a\n"})
	r.write(map[string]string{"b.go": "b\n"})
	r.git("add", "-A")
	r.git("commit", "-q", "--fixup="+c1)
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if prHasProblem(a, prProblemUnattributed) || len(a.Items) != 1 {
		t.Fatalf("the fixup is not attributed to its target's item: %+v", a.Problems)
	}
	prTidyOK(t, r)
	if got := r.subjects(); len(got) != 1 {
		t.Fatalf("subjects after tidy = %q", got)
	}
	if msg := r.git("log", "-1", "--format=%B"); strings.Count(msg, "Refs:") != 1 {
		t.Fatalf("want one Refs trailer:\n%s", msg)
	}
}

func TestPRTidyFoldsFixupIntoUnattributedTarget(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("tweak docs", map[string]string{"d.md": "one\n"})
	r.commit("squash! tweak docs", map[string]string{"d.md": "two\n"})
	prTidyOK(t, r)
	if got := r.subjects(); len(got) != 1 || got[0] != "tweak docs" {
		t.Fatalf("subjects after tidy = %q", got)
	}
	if msg := r.git("log", "-1", "--format=%B"); strings.Contains(msg, "Refs:") {
		t.Fatalf("a commit with no work item got a Refs trailer:\n%s", msg)
	}
}

func TestPRTidyKeepsForeignTrailersAndOneRefsLine(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit(prItemA+": add x\r\n\r\nBody.\r\n\r\nFixes: #384\r\nRefs: "+prItemA+", trk-12345678\r\n\r\nCo-Authored-By: A <a@example.com>", map[string]string{"x.go": "1\n"})
	r.commit("extend x\n\nRefs: "+prItemA, map[string]string{"x.go": "2\n"})
	prTidyOK(t, r)
	msg := r.git("log", "-1", "--format=%B")
	for _, want := range []string{"Body.", "Fixes: #384", "Refs: trk-12345678", "Refs: " + prItemA + "\n", "Co-Authored-By: A <a@example.com>", "- extend x"} {
		if !strings.Contains(msg+"\n", want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Count(msg, prItemA) != 2 { // the subject and one trailer
		t.Errorf("the item id repeats:\n%s", msg)
	}
}

func TestPRRangeSurvivesSeparatorByteInMessage(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit(prItemA+": foo\x1ebar", map[string]string{"a.go": "a\n"})
	rg, err := loadPRRange(r.dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(rg.Commits) != 1 || rg.Commits[0].Owner != prItemA || len(rg.Commits[0].Files) != 1 {
		t.Fatalf("commits = %+v", rg.Commits)
	}
}

func TestPRTidyConflictNamesPathWithSpacesAndRestores(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit(prItemA+": one", map[string]string{"my file.txt": "one\n"})
	r.commit(prItemB+": two", map[string]string{"my file.txt": "two\n"})
	r.commit(prItemA+": three", map[string]string{"my file.txt": "three\n"})
	head := r.head()
	_, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "in my file.txt") || !strings.Contains(err.Error(), "two") {
		t.Fatalf("conflict error = %v", err)
	}
	if r.head() != head || r.git("symbolic-ref", "--short", "HEAD") != "feature" {
		t.Fatal("the branch was not put back")
	}
}

// A fixup that undoes its target leaves nothing to commit. Whatever git does
// with it, tidy must not report a collision with nothing.
func TestPRTidyNetEmptyGroupIsNotReportedAsCollision(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit(prItemA+": tweak", map[string]string{"README.md": "x\n"})
	r.commit("fixup! "+prItemA+": tweak", map[string]string{"README.md": "base\n"})
	head, tree := r.head(), r.headTree()
	_, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{})
	if err != nil && (strings.Contains(err.Error(), "collided with") || r.head() != head) {
		t.Fatalf("error = %v, head moved = %v", err, r.head() != head)
	}
	if r.headTree() != tree {
		t.Fatal("the tree changed")
	}
}

// A commit that lands after the plan is in no todo line. Tidy must refuse
// rather than drop it.
func TestPRTidyRefusesWhenBranchMovedAfterPlan(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit(prItemA+": one", map[string]string{"a.go": "1\n"})
	r.commit(prItemA+": two", map[string]string{"a.go": "2\n"})
	rg, err := loadPRRange(r.dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	late := r.commit(prItemB+": late", map[string]string{"c.go": "c\n"})
	res := &prTidyResult{Groups: planPRTidy(rg.Commits)}
	if err := prApplyTidy(r.dir, "feature", rg, res, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "moved") {
		t.Fatalf("error = %v", err)
	}
	if r.head() != late {
		t.Fatal("the late commit was lost")
	}
}

func TestPRTidyDryRunWorksOnPushedBranch(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit(prItemA+": one", map[string]string{"a.go": "1\n"})
	r.commit(prItemA+": two", map[string]string{"a.go": "2\n"})
	remote := filepath.Join(t.TempDir(), "remote.git")
	r.git("init", "-q", "--bare", remote)
	r.git("remote", "add", "origin", remote)
	r.git("push", "-q", "-u", "origin", "feature")
	var out strings.Builder
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{DryRun: true}, &out); err != nil || !strings.Contains(out.String(), "Dry run") {
		t.Fatalf("dry run on a pushed branch: %v\n%s", err, out.String())
	}
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "--allow-pushed") {
		t.Fatalf("a real rewrite of pushed commits must need the flag: %v", err)
	}
}

// A review note sits on a tree for the whole repo. A branch that changes
// nothing must not pass on the review of the branch that produced its base.
func TestPRAuditEmptyBranchDoesNotReuseAnOlderReview(t *testing.T) {
	r := newPRTestRepo(t)
	r.git("checkout", "-q", "main")
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev"}); err != nil {
		t.Fatal(err)
	}
	r.git("checkout", "-q", "feature")
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !prHasProblem(a, prProblemEmptyRange) || !prHasProblem(a, prProblemNoReview) {
		t.Fatalf("an empty branch passed: %+v", a.Problems)
	}
	r.git("commit", "-q", "--allow-empty", "-m", prItemB+": bump")
	if a, err = buildPRAudit(r.dir, "main", nil); err != nil || !prHasProblem(a, prProblemNoReview) {
		t.Fatalf("a no-op branch reused the base's review: %v %+v", err, a.Problems)
	}
}

func TestPRAuditListsBothSidesOfARenameAndTrackedEdits(t *testing.T) {
	r := newPRTestRepo(t)
	r.git("mv", "README.md", "READ.md")
	r.git("commit", "-q", "-m", prItemA+": rename")
	r.write(map[string]string{"READ.md": "edited\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range a.Files {
		paths = append(paths, f.Path)
	}
	if got := strings.Join(paths, ","); got != "READ.md,README.md" {
		t.Fatalf("changed files = %q", got)
	}
	if !prHasProblem(a, prProblemDirtyTree) {
		t.Fatal("an unstaged edit to a tracked file was not flagged")
	}
}

func TestPRTemplateDirSkipsHiddenAndNonMarkdownFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "PULL_REQUEST_TEMPLATE")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{".DS_Store": "\x00bin", "a.txt": "no", "feature.md": "## What\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rel, text := findPRTemplate(root); rel != ".github/PULL_REQUEST_TEMPLATE/feature.md" || text != "## What\n" {
		t.Fatalf("template = %q %q", rel, text)
	}
}
