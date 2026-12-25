package plantmpl_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/plan/plantmpl"
)

func TestDesignSectionApprovalCheckbox(t *testing.T) {
	d := &plantmpl.DesignSection{}
	var buf bytes.Buffer
	if err := d.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := buf.String()
	if !strings.Contains(html, `data-section="design"`) {
		t.Error(`output missing data-section="design"`)
	}
	if !strings.Contains(html, `data-comment-for="design"`) {
		t.Error(`output missing data-comment-for="design"`)
	}
}
