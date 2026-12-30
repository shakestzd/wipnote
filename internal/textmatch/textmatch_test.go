package textmatch

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	doc := Doc{Head: "Sync tool", Note: "copies rows", Text: "first line\nrows of data\nsync the rows of data\n"}
	for query, want := range map[string]struct {
		ok    bool
		score int
		line  int
	}{
		"sync":         {true, 11, 3}, // head 10, text 1
		"ROWS":         {true, 7, 2},  // note 5, text 2
		"sync data":    {true, 13, 3}, // the line with both words wins
		"tool":         {true, 10, 0}, // in the head only: no line
		"sync missing": {false, 0, 0}, // every word must match
		"":             {false, 0, 0},
	} {
		got, ok := Match(doc, Terms(query))
		if ok != want.ok || got.Score != want.score || got.Line != want.line {
			t.Errorf("%q: got %+v ok=%v, want %+v", query, got, ok, want)
		}
	}
}

func TestMatch_BoundsTextCountAndSnippet(t *testing.T) {
	got, ok := Match(Doc{Text: strings.Repeat("é ", 500)}, []string{"é"})
	if !ok || got.Score != 20 {
		t.Fatalf("score = %d, want 20", got.Score)
	}
	if n := len([]rune(got.Snippet)); n != 201 || !strings.HasSuffix(got.Snippet, "…") {
		t.Fatalf("snippet has %d characters: %q", n, got.Snippet)
	}
}
