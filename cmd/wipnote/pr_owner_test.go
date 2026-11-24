package main

import (
	"strings"
	"testing"
)

// A spike id beside exactly one feat- or bug- id does not own the commit:
// the feature or bug does, and the spike is a reference (feat-a2deb179).
const prSpike = "spk-11111111"

func TestPRAuditSpikeBesideOneFeatureIsAReference(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("add a\n\nRefs: spk-11111111, feat-aaaaaaaa", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if hasProblem(a, prProblemMultiItem) || hasProblem(a, prProblemUnattributed) {
		t.Fatalf("a spike beside one feature is not a multi-item commit: %+v", a.Problems)
	}
	c := a.Commits[0]
	if c.Owner != prItemA || len(c.Also) != 1 || c.Also[0] != prSpike {
		t.Fatalf("owner = %q also = %v, want %s also %s", c.Owner, c.Also, prItemA, prSpike)
	}
	if len(a.Items) != 1 || a.Items[0].ID != prItemA {
		t.Fatalf("item rows = %+v, want only %s", a.Items, prItemA)
	}
	var out strings.Builder
	writePRAudit(&out, a)
	if !strings.Contains(out.String(), "also references "+prSpike) {
		t.Fatalf("text output must say the spike is a reference:\n%s", out.String())
	}
}

func TestPRAuditSpikeBesideBugIsAReference(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("fix crash (bug-cccccccc)\n\nRefs: spk-11111111", map[string]string{"c.go": "c\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if hasProblem(a, prProblemMultiItem) || a.Commits[0].Owner != prItemC {
		t.Fatalf("owner = %q problems = %+v, want %s and no multi-item", a.Commits[0].Owner, a.Problems, prItemC)
	}
}

func TestPRAuditTwoFeaturesAndASpikeStayAProblem(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("shared\n\nRefs: feat-aaaaaaaa, feat-bbbbbbbb, spk-11111111", map[string]string{"a.go": "a\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(a, prProblemMultiItem) || a.Commits[0].Owner != "" {
		t.Fatalf("owner = %q problems = %+v, want no owner and a multi-item problem", a.Commits[0].Owner, a.Problems)
	}
}

func TestPRAuditSpikeAloneOwnsTheCommit(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("probe the parser\n\nRefs: spk-11111111", map[string]string{"probe.go": "p\n"})
	a, err := buildPRAudit(r.dir, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Commits[0].Owner != prSpike || hasProblem(a, prProblemUnattributed) || hasProblem(a, prProblemMultiItem) {
		t.Fatalf("owner = %q problems = %+v, want %s and no attribution problem", a.Commits[0].Owner, a.Problems, prSpike)
	}
}

func TestPRTidyGroupsBySpikeReferencingCommitsOwner(t *testing.T) {
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "a\n"})
	r.commit("feat-bbbbbbbb: add b", map[string]string{"b.go": "b\n"})
	r.commit("extend a\n\nRefs: spk-11111111, feat-aaaaaaaa", map[string]string{"a2.go": "a2\n"})
	if _, err := runPRTidy(r.dir, "main", prTidyOptions{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if got := r.subjects(); len(got) != 2 || got[0] != "feat-aaaaaaaa: add a" {
		t.Fatalf("subjects after tidy = %q", got)
	}
	msg := r.git("log", "-1", "--format=%B", "HEAD~1")
	if n := strings.Count(msg, "Refs:"); n != 1 {
		t.Fatalf("want one Refs trailer, got %d:\n%s", n, msg)
	}
	if !strings.Contains(msg, "Refs: feat-aaaaaaaa, spk-11111111") {
		t.Fatalf("the Refs trailer must name the owner, then the spike:\n%s", msg)
	}
}
