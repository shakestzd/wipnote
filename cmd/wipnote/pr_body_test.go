package main

import (
	"strings"
	"testing"
)

func bodyTestRepo(t *testing.T) *prTestRepo {
	t.Helper()
	r := newPRTestRepo(t)
	r.commit("feat-aaaaaaaa: add a", map[string]string{"a.go": "one\ntwo\nthree\n"})
	r.commit("tweak docs", map[string]string{"doc.md": "d\n"})
	return r
}

func TestPRBodyWithoutTemplatePrintsDefaultOutline(t *testing.T) {
	r := bodyTestRepo(t)
	store := fakePRStore{prItemA: {Title: "Add the a helper", Why: "callers repeat it", DoneWhen: "callers use it", LastGate: "pass at 2026-01-01 10:00Z"}}
	var out strings.Builder
	if err := writePRBody(&out, r.dir, "main", store); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{
		prItemA, "Add the a helper", "callers repeat it", "callers use it", "pass at 2026-01-01 10:00Z",
		"a.go", "+3", "tweak docs", "no review recorded",
		"Summary", "Changes by work item", "How it was checked", "Review", "Not checked",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("body lacks %q:\n%s", want, s)
		}
	}
	unattributed := strings.Index(s, "Unattributed")
	if unattributed < 0 || strings.Index(s, "tweak docs") < unattributed {
		t.Errorf("tweak docs must be listed under the unattributed heading:\n%s", s)
	}
}

func TestPRBodyPrintsRepoTemplateVerbatim(t *testing.T) {
	r := bodyTestRepo(t)
	template := "## What\n\n<!-- describe -->\n\n## Testing\n- [ ] unit\n"
	r.write(map[string]string{".github/PULL_REQUEST_TEMPLATE/feature.md": "other\n", ".github/pull_request_template.md": template})
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev", Findings: 1, Fixed: 1}); err == nil {
		t.Fatal("the template files are untracked, so the review must be refused")
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "add the pr template")
	if err := recordPRReview(r.dir, prReviewInput{By: "roborev", Findings: 1, Fixed: 1}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := writePRBody(&out, r.dir, "main", nil); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, template) {
		t.Fatalf("body must hold the template verbatim:\n%s", s)
	}
	if !strings.Contains(s, ".github/pull_request_template.md") {
		t.Errorf("body must name the template path:\n%s", s)
	}
	if strings.Contains(s, "How it was checked") {
		t.Errorf("with a template the default outline must not print:\n%s", s)
	}
	if !strings.Contains(s, "roborev") {
		t.Errorf("body must show the recorded review:\n%s", s)
	}
}

func TestPRBodyUsesFirstFileInTemplateDirectory(t *testing.T) {
	r := bodyTestRepo(t)
	r.write(map[string]string{
		".github/PULL_REQUEST_TEMPLATE/b_bug.md":     "bug template\n",
		".github/PULL_REQUEST_TEMPLATE/a_feature.md": "feature template\n",
	})
	var out strings.Builder
	if err := writePRBody(&out, r.dir, "main", nil); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); !strings.Contains(s, "feature template") || strings.Contains(s, "bug template") {
		t.Fatalf("want only the first template in the directory:\n%s", s)
	}
}
