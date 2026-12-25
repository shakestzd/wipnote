package plantmpl_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/plan/plantmpl"
)

// ---------------------------------------------------------------------------
// QuestionsSection.Render — decision cards
// ---------------------------------------------------------------------------

func TestQuestionsSectionRadioButtonAttributes(t *testing.T) {
	qs := &plantmpl.QuestionsSection{
		Cards: []plantmpl.DecisionCard{
			{ID: "q2", Text: "Pick one", Options: []string{"Alpha", "Beta"}},
		},
	}

	var buf bytes.Buffer
	if err := qs.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()
	if !strings.Contains(html, `name="q2"`) {
		t.Error(`radio missing name="q2"`)
	}
	if !strings.Contains(html, `data-question="q2"`) {
		t.Error(`radio missing data-question="q2"`)
	}
	if !strings.Contains(html, `value="Alpha"`) {
		t.Error(`radio missing value="Alpha"`)
	}
	if !strings.Contains(html, `value="Beta"`) {
		t.Error(`radio missing value="Beta"`)
	}
}

func TestQuestionsSectionPreSelectedRadioGetsChecked(t *testing.T) {
	qs := &plantmpl.QuestionsSection{
		Cards: []plantmpl.DecisionCard{
			{ID: "q3", Text: "Pick one", Options: []string{"Yes", "No"}, Selected: "Yes"},
		},
	}

	var buf bytes.Buffer
	if err := qs.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()
	if !strings.Contains(html, `value="Yes" checked`) {
		t.Error(`selected option missing checked attribute`)
	}
	// Unselected option should not have checked
	if strings.Contains(html, `value="No" checked`) {
		t.Error(`unselected option should not have checked attribute`)
	}
}

func TestQuestionsSectionRationaleTextarea(t *testing.T) {
	qs := &plantmpl.QuestionsSection{
		Cards: []plantmpl.DecisionCard{
			{ID: "q4", Text: "Text", Options: []string{"A"}, Rationale: "Because of X"},
		},
	}

	var buf bytes.Buffer
	if err := qs.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()
	if !strings.Contains(html, `data-question-rationale="q4"`) {
		t.Error(`textarea missing data-question-rationale="q4"`)
	}
	if !strings.Contains(html, "Because of X") {
		t.Error("textarea missing existing rationale text")
	}
}
