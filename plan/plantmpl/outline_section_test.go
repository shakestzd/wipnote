package plantmpl_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/plan/plantmpl"
)

func TestOutlineSectionApprovalCheckbox(t *testing.T) {
	o := &plantmpl.OutlineSection{}
	var buf bytes.Buffer
	if err := o.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := buf.String()
	if !strings.Contains(html, `data-section="outline"`) {
		t.Error(`output missing data-section="outline"`)
	}
	if !strings.Contains(html, `data-comment-for="outline"`) {
		t.Error(`output missing data-comment-for="outline"`)
	}
}
