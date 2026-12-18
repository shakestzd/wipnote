package hooks

import (
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/workitem"
)

// seedSpecProject writes one feature with the given description and the
// research gate off, so only the spec advisory can speak.
func seedSpecProject(t *testing.T, description string) (string, string) {
	t.Helper()
	t.Setenv(DelegateRunEnv, "")
	root, id := seedResearchProject(t, "off", nil)
	p, err := workitem.Open(root+"/.wipnote", "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.Features.Edit(id).SetDescription(description).Save(); err != nil {
		t.Fatal(err)
	}
	return root, id
}

func TestSpecDispatch_NoCriteriaAdvises(t *testing.T) {
	root, id := seedSpecProject(t, "Fix the menu.\n\nWhy\nIt overflows.")
	got := checkSpecDispatchGuard(coderDispatch(id), &toolUseContext{ProjectDir: root})
	if !strings.Contains(got, id) || !strings.Contains(got, "Acceptance Criteria") {
		t.Fatalf("want the spec advisory naming %s, got %q", id, got)
	}
}

func TestSpecDispatch_WithCriteriaSilent(t *testing.T) {
	root, id := seedSpecProject(t, "Fix the menu.\n\nAcceptance Criteria\n1. The menu fits.")
	if got := checkSpecDispatchGuard(coderDispatch(id), &toolUseContext{ProjectDir: root}); got != "" {
		t.Fatalf("item has criteria, got %q", got)
	}
}

func TestSpecDispatch_RootCoderDispatchOnly(t *testing.T) {
	root, id := seedSpecProject(t, "Fix the menu.")
	ctx := &toolUseContext{ProjectDir: root}
	researcher := &CloudEvent{ToolName: "Task", ToolInput: map[string]any{
		"subagent_type": "wipnote:researcher", "prompt": "Research " + id}}
	if got := checkSpecDispatchGuard(researcher, ctx); got != "" {
		t.Errorf("researcher dispatch advised: %q", got)
	}
	if got := checkSpecDispatchGuard(coderDispatch(id), &toolUseContext{ProjectDir: root, IsSubagent: true}); got != "" {
		t.Errorf("subagent dispatch advised: %q", got)
	}
	t.Setenv(DelegateRunEnv, "dlg-test")
	if got := checkSpecDispatchGuard(coderDispatch(id), ctx); got != "" {
		t.Errorf("delegate worker dispatch advised: %q", got)
	}
}

// A false positive must never stop a dispatch, so the guard never blocks.
func TestSpecDispatch_AdvisesOnlyEvenInYolo(t *testing.T) {
	root, id := seedSpecProject(t, "Fix the menu.")
	for _, yolo := range []bool{false, true} {
		st := &preToolState{event: coderDispatch(id), ctx: &toolUseContext{ProjectDir: root, IsYoloMode: yolo}}
		st.yoloContext = yolo
		if out := guardSpecDispatch(st); out != nil {
			t.Errorf("yolo=%v: dispatch blocked: %+v", yolo, out)
		}
		if len(st.researchAdvice) != 1 {
			t.Errorf("yolo=%v: advice = %q, want one advisory", yolo, st.researchAdvice)
		}
	}
}

func TestSpecDispatch_OnlyFirstItemChecked(t *testing.T) {
	root, target := seedSpecProject(t, "Fix the menu.\n\nAcceptance Criteria\n1. The menu fits.")
	p, err := workitem.Open(root+"/.wipnote", "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	cited, err := p.Features.Create("Cited for context only")
	if err != nil {
		t.Fatal(err)
	}
	event := coderDispatch(target + " using the API from " + cited.ID)
	if got := checkSpecDispatchGuard(event, &toolUseContext{ProjectDir: root}); got != "" {
		t.Fatalf("a cited item must not trigger the advisory, got %q", got)
	}
}

func TestSpecDispatch_EmptySectionsCountAsMissing(t *testing.T) {
	cases := map[string]struct{ description, spec string }{
		"acceptance criteria": {description: "Fix.\n\nAcceptance Criteria\n\nNotes\nLater."},
		"done when":           {description: "Fix.\n\nDone when\n"},
		"spec section":        {description: "Fix.", spec: `<section class="spec"></section>`},
		"spec title only":     {description: "Fix.", spec: "<section class=\"spec\"><pre>## Acceptance Criteria\n\n</pre></section>"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root, id := seedSpecProject(t, c.description)
			if c.spec != "" {
				addToArticle(t, root, id, c.spec)
			}
			if got := checkSpecDispatchGuard(coderDispatch(id), &toolUseContext{ProjectDir: root}); got == "" {
				t.Fatal("an empty section must count as missing")
			}
		})
	}
}

func addToArticle(t *testing.T, root, id, markup string) {
	t.Helper()
	path := filepath.Join(root, ".wipnote", "features", id+".html")
	html, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(html), "</article>", markup+"</article>", 1)
	if edited == string(html) {
		t.Fatal("fixture has no </article>")
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSpecDispatch_ReachesAdditionalContext(t *testing.T) {
	clearNestedEnv(t)
	clearHerdrEnv(t)
	t.Setenv("WIPNOTE_NO_AUTO_WRITER", "1")
	root, id := seedSpecProject(t, "Fix the menu.")
	t.Setenv("CLAUDE_PROJECT_DIR", root)
	t.Setenv("WIPNOTE_PROJECT_DIR", root)
	event := coderDispatch(id)
	event.SessionID, event.CWD = "sess-spec-dispatch", root
	res, err := PreToolUse(event)
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || res.Decision == "block" || !strings.Contains(res.AdditionalContext, "Acceptance Criteria") {
		t.Fatalf("want the advisory in additionalContext, got %+v", res)
	}
}

// `wipnote spec generate --insert` keeps criteria in a spec section, outside
// the description.
func TestSpecDispatch_SpecSectionCountsAsCriteria(t *testing.T) {
	root, id := seedSpecProject(t, "Fix the menu.")
	path := filepath.Join(root, ".wipnote", "features", id+".html")
	html, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	spec := "<section class=\"spec\"><pre>## Acceptance Criteria\n1. [ ] The menu fits.</pre></section></article>"
	edited := strings.Replace(string(html), "</article>", spec, 1)
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := checkSpecDispatchGuard(coderDispatch(id), &toolUseContext{ProjectDir: root}); got != "" {
		t.Fatalf("item has a spec section, got %q", got)
	}
}

func TestSpecDispatch_EachCoderRequestChecked(t *testing.T) {
	root, filled := seedSpecProject(t, "Fix the menu.\n\nAcceptance Criteria\n1. The menu fits.")
	p, err := workitem.Open(root+"/.wipnote", "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	bare, err := p.Features.Create("Second unit of work")
	if err != nil {
		t.Fatal(err)
	}
	event := &CloudEvent{ToolName: "spawn_agents", ToolInput: map[string]any{"agents": []any{
		map[string]any{"agent_type": "feature-coder", "message": "Implement " + filled},
		map[string]any{"agent_type": "patch-coder", "message": "Implement " + bare.ID},
	}}}
	got := checkSpecDispatchGuard(event, &toolUseContext{ProjectDir: root})
	if strings.Count(got, "wipnote spec advisory") != 1 || !strings.Contains(got, bare.ID) || strings.Contains(got, filled) {
		t.Fatalf("want one advisory naming %s, got %q", bare.ID, got)
	}
}

// A spec can hold a problem statement and still state no criteria.
func TestSpecDispatch_SpecWithoutCriteria(t *testing.T) {
	cases := map[string]struct {
		spec   string
		advise bool
	}{
		"empty criteria":     {"# Spec: x\n\n## Problem\nIt overflows.\n\n## Acceptance Criteria\n\n## Files\n- a.go\n", true},
		"bare checkbox":      {"## Problem\nIt overflows.\n\n## Acceptance Criteria\n1. [ ] \n", true},
		"filled done when":   {"## Problem\nIt overflows.\n\n## Done when\nThe menu fits.\n", false},
		"added requirements": {"## ADDED Requirements\n\n### Requirement: Fit\nThe implementation SHALL ensure: it fits\n", false},
		"heading only":       {"## Acceptance Criteria\n\n### Notes\n\n## Files\n- a.go\n", true},
		"unfilled template":  {unfilledTemplate(t), true},
		"line under heading": {"## Acceptance Criteria\n\n### Menu\n1. [ ] The menu fits.\n", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root, id := seedSpecProject(t, "Fix the menu.")
			addToArticle(t, root, id, "<section class=\"spec\"><pre>\n"+c.spec+"</pre></section>")
			got := checkSpecDispatchGuard(coderDispatch(id), &toolUseContext{ProjectDir: root})
			if (got != "") != c.advise {
				t.Fatalf("advise=%v, got %q", c.advise, got)
			}
		})
	}
}

// unfilledTemplate is the shipped spec template, escaped the way
// `wipnote spec generate --insert` stores a spec.
func unfilledTemplate(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../plugin/templates/spec-template.md")
	if err != nil {
		t.Fatal(err)
	}
	return html.EscapeString(string(data))
}
