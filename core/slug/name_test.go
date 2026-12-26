package slug_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/slug"
)

// TestWorkerName pins the worker and session name <item-id>-<slug>, cut to
// slug.NameWidth on a word boundary (plan-28b4a7f6 slice 15).
func TestWorkerName(t *testing.T) {
	for _, tc := range []struct{ id, title, want string }{
		{"feat-b11344a3", "Name sessions by work item", "feat-b11344a3-name-sessions-by"},
		{"bug-0a1b2c3d", "Fix: crash!", "bug-0a1b2c3d-fix-crash"},
		{"spk-0a0b0c0d", "", "spk-0a0b0c0d"},
		{"feat-0a1b2c3d", "  ¡¿ ", "feat-0a1b2c3d"},
		{" FEAT-0A1B2C3D ", "Hello", "feat-0a1b2c3d-hello"},
		{"feat-0a1b2c3d", "supercalifragilisticexpialidocious", "feat-0a1b2c3d-supercalifragilist"},
	} {
		got := slug.WorkerName(tc.id, tc.title)
		if got != tc.want {
			t.Errorf("WorkerName(%q, %q) = %q, want %q", tc.id, tc.title, got, tc.want)
		}
		if len(got) > slug.NameWidth || strings.HasSuffix(got, "-") {
			t.Errorf("WorkerName(%q, %q) = %q: over %d or ends in a hyphen", tc.id, tc.title, got, slug.NameWidth)
		}
	}
	// Other side: no work item gives no name, so callers keep their old name.
	if got := slug.WorkerName("", "A title"); got != "" {
		t.Fatalf("no item gave %q, want empty", got)
	}
}

// TestWorkTitle is the shared rule behind Claude session titles and herdr pane
// labels: the title alone, and the id only when there is no title.
func TestWorkTitle(t *testing.T) {
	if got := slug.WorkTitle("feat-1", "  spread\n over\tlines ", 48); got != "spread over lines" {
		t.Fatalf("WorkTitle = %q", got)
	}
	if got := slug.WorkTitle(" feat-1 ", " \n", 48); got != "feat-1" {
		t.Fatalf("no title = %q", got)
	}
	long := slug.WorkTitle("feat-8d3d6bdd", strings.Repeat("é long ", 20), 48)
	if utf8.RuneCountInString(long) != 48 || !strings.HasSuffix(long, "…") || !strings.HasPrefix(long, "é long") {
		t.Fatalf("long = %q", long)
	}
	if got := slug.WorkTitle("", "", 48); got != "" {
		t.Fatalf("nothing to name = %q, want empty", got)
	}
}

func TestCutWordsTreatsAnySpaceAsABoundary(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"hello world\tmore", 11, "hello world"},
		{"hello world\nmore", 11, "hello world"},
		{"hello\tworld", 8, "hello"},
		{"hello\nworld", 8, "hello"},
		{"two words", 0, ""},
		{"two words", -5, ""},
	}
	for _, c := range cases {
		if got := slug.CutWords(c.in, c.width); got != c.want {
			t.Errorf("CutWords(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}
