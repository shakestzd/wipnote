package prfollow

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

func TestEntrySurvivesItsNote(t *testing.T) {
	findings := []gitwatch.Finding{
		{ID: "PRRT_abc-1", Version: "9", Path: "cmd/x/y.go", Line: 40},
		{ID: "check:CI/unit (linux)", Version: shaA},
		{ID: "check | odd\nid", Version: shaA, Path: "a | b", Line: 3},
		{ID: strings.Repeat("x", 120), Version: strings.Repeat("y", 120), Path: strings.Repeat("z", 120), Line: 123456},
		{ID: strings.Repeat("x", 500), Version: strings.Repeat("y", 500), Path: strings.Repeat("z", 500), Line: 1},
	}
	for _, f := range findings {
		want := newEntry(7, EventPushed, f)
		want.Commit = shaB
		if f.Path != "" {
			want.madeFor = fixOf(PullRequest{Head: shaA, Base: strings.Repeat("b", 120)}, f)
		}
		got, ok := ParseEntry(want.String())
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%q came back as %+v (%v), want %+v", want.String(), got, ok, want)
		}
		if n := len(want.String()); n > 600 {
			t.Errorf("a note holds 600 characters, this entry has %d", n)
		}
	}
}

// An earlier version wrote no base branch, or no head either.
func TestParseEntryReadsAnOlderCandidate(t *testing.T) {
	for _, end := range []string{"", " | " + shaA} {
		e, ok := ParseEntry("pr-follow PR 7 | candidate | 1 | a | - | " + shaB + end)
		if !ok || e.Commit != shaB || e.Base != "" {
			t.Errorf("%q: %+v, %v", end, e, ok)
		}
	}
}

// A note that looks like a credential or names a home folder is refused by
// wipnote note, and the state would be lost.
func TestEntryNeverLooksLikeASecretOrAHomePath(t *testing.T) {
	f := gitwatch.Finding{ID: "auth" + ": login", Version: "token" + "=abc", Path: "/home/" + "someone/token", Line: 40}
	text := newEntry(7, EventAttempt, f).String()
	if secretscan.Match([]byte(text)) || strings.Contains(text, "someone") || strings.Contains(text, "login") {
		t.Errorf("entry %q", text)
	}
	if _, ok := ParseEntry(text); !ok {
		t.Errorf("%q does not parse", text)
	}
}

func TestParseEntrySkipsOtherNotes(t *testing.T) {
	for _, text := range []string{"", "ship it", "pr-follow is nice", "pr-follow PR x | pushed | 1 | a | - | -",
		"pr-follow PR 7 | merged | 1 | a | - | -", "pr-follow PR 7 | pushed | 1 | a | -"} {
		if e, ok := ParseEntry(text); ok {
			t.Errorf("%q parsed as %+v", text, e)
		}
	}
}

func TestEntryHoldsNoCommentText(t *testing.T) {
	f := gitwatch.Finding{ID: "t1", Version: "1", Title: "TITLE", Text: "BODY", Author: "AUTHOR"}
	for _, word := range []string{"TITLE", "BODY", "AUTHOR"} {
		if strings.Contains(newEntry(7, EventAttempt, f).String(), word) {
			t.Errorf("the note holds %s", word)
		}
	}
}
