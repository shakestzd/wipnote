package main

import (
	"strings"
	"testing"
)

// ---- parseAstGrepJSON tests ----

func TestParseAstGrepJSON_Array(t *testing.T) {
	input := `[{"file":"foo.go","range":{"start":{"line":41}},"lines":"func Foo() {}"}]`
	matches, err := parseAstGrepJSON([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("want 1 match, got %d", len(matches))
	}
	if matches[0].File != "foo.go" {
		t.Errorf("file: got %q, want %q", matches[0].File, "foo.go")
	}
	if matches[0].Range.Start.Line != 41 {
		t.Errorf("line: got %d, want 41", matches[0].Range.Start.Line)
	}
}

func TestParseAstGrepJSON_NDJSON(t *testing.T) {
	input := `{"file":"bar.go","range":{"start":{"line":9}},"lines":"fmt.Println(x)"}` + "\n" +
		`{"file":"baz.go","range":{"start":{"line":0}},"lines":"fmt.Println(y)"}`
	matches, err := parseAstGrepJSON([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("want 2 matches, got %d", len(matches))
	}
}

func TestParseAstGrepJSON_Empty(t *testing.T) {
	for _, in := range []string{"", "[]", "null"} {
		matches, err := parseAstGrepJSON([]byte(in))
		if err != nil {
			t.Errorf("input %q: unexpected error: %v", in, err)
		}
		if len(matches) != 0 {
			t.Errorf("input %q: want 0 matches, got %d", in, len(matches))
		}
	}
}

// ---- collapseSnippet tests ----

func TestCollapseSnippet_Whitespace(t *testing.T) {
	in := "func Foo() {\n\treturn nil\n}"
	got := collapseSnippet(in)
	if strings.Contains(got, "\n") || strings.Contains(got, "\t") {
		t.Errorf("expected collapsed whitespace, got: %q", got)
	}
	if got != "func Foo() { return nil }" {
		t.Errorf("unexpected collapse result: %q", got)
	}
}

func TestCollapseSnippet_ANSI(t *testing.T) {
	in := "\x1b[32mfunc\x1b[0m Foo() {}"
	got := collapseSnippet(in)
	if strings.Contains(got, "\x1b") {
		t.Errorf("ANSI not stripped: %q", got)
	}
	if got != "func Foo() {}" {
		t.Errorf("unexpected result: %q", got)
	}
}

func TestCollapseSnippet_Cap(t *testing.T) {
	long := strings.Repeat("a", 300)
	got := collapseSnippet(long)
	if len([]rune(got)) > searchMaxSnippetLen {
		t.Errorf("snippet not capped: length %d", len(got))
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("expected ellipsis suffix, got: %q", got[:20])
	}
}

// ---- buildAstGrepArgs tests ----

func TestBuildAstGrepArgs_WithLang(t *testing.T) {
	args := buildAstGrepArgs("fmt.Println($$$)", searchOpts{lang: "go", limit: 50})
	if !searchSliceContains(args, "-l") {
		t.Error("-l flag missing")
	}
	idx := searchSliceIndexOf(args, "-l")
	if idx+1 >= len(args) || args[idx+1] != "go" {
		t.Error("-l should be followed by 'go'")
	}
}

func TestBuildAstGrepArgs_DefaultPathOmitted(t *testing.T) {
	args := buildAstGrepArgs("x", searchOpts{path: ".", limit: 50})
	if searchSliceContains(args, ".") {
		t.Errorf("default path '.' should be omitted, args: %v", args)
	}
}

// helpers

func searchSliceContains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

func searchSliceIndexOf(ss []string, s string) int {
	for i, v := range ss {
		if v == s {
			return i
		}
	}
	return -1
}
