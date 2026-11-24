package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPRReviewedStoresOneJSONLineOnTheTree(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev", Findings: 3, Fixed: 3}); err != nil {
		t.Fatal(err)
	}
	raw := r.git("notes", "--ref=refs/notes/wipnote-review", "show", r.headTree())
	if strings.Count(raw, "\n") != 0 {
		t.Fatalf("note must be one line, got %q", raw)
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		t.Fatalf("note is not JSON: %v: %q", err, raw)
	}
	if rec["by"] != "roborev" || rec["findings"] != float64(3) || rec["fixed"] != float64(3) {
		t.Fatalf("note = %v", rec)
	}
	got, err := readPRReview(r.dir, r.headTree())
	if err != nil || got == nil || got.By != "roborev" || got.At == "" {
		t.Fatalf("readPRReview = %+v, %v", got, err)
	}
}

func TestPRReviewedRefusesDirtyTree(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.write(map[string]string{"a.go": "changed\n"})
	err := recordPRReview(r.dir, prReviewInput{By: "roborev"})
	if err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("want a refusal naming uncommitted changes, got %v", err)
	}
}

func TestPRReviewedRefusesOpenFindingsWithoutNote(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev", Findings: 3, Fixed: 1}); err == nil {
		t.Fatal("want a refusal when findings exceed fixed with no note")
	}
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev", Findings: 3, Fixed: 1, Note: "two are style nits"}); err != nil {
		t.Fatalf("a note explaining the open findings must be accepted: %v", err)
	}
	if err := recordPRReview(r.dir, prReviewInput{}); err == nil {
		t.Fatal("want a refusal with no --by")
	}
}

func TestPRReviewSurvivesTidyAndGoesStaleOnNewCommit(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
	r.commit("feat-aaaaaaaa: extend a", map[string]string{"a2.go": "a2\n"})
	if err := recordPRReview(r.dir, prReviewInput{By: "codex review", Findings: 1, Fixed: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.ReviewState != "current" || a.Review == nil || a.Review.By != "codex review" {
		t.Fatalf("after tidy: ReviewState = %q review = %+v, want current by codex review", a.ReviewState, a.Review)
	}
	if hasProblem(a, prProblemNoReview) || hasProblem(a, prProblemStaleReview) {
		t.Fatalf("after tidy the review must still count: %+v", a.Problems)
	}

	r.commit("feat-bbbbbbbb: one more change", map[string]string{"b.go": "b2\n"})
	a, err = buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.ReviewState != "stale" || !hasProblem(a, prProblemStaleReview) {
		t.Fatalf("after a new commit: ReviewState = %q problems = %+v, want stale", a.ReviewState, a.Problems)
	}
}
