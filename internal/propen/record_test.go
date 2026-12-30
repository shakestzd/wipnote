package propen

import (
	"strings"
	"testing"
)

func TestFindPass(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	rec := func(tree, base, result string) string {
		return Record{Number: 7, URL: "https://github.com/acme/widgets/pull/7", Verdict: Verdict{Result: result}, Reviewer: "codex",
			Base: base, Commit: strings.Repeat("1", 40), Tree: tree, Run: "run-1"}.String()
	}
	good := rec(a, "main", "merge")
	for name, tc := range map[string]struct {
		notes []string
		want  bool
	}{
		"none":                       {nil, false},
		"another note":               {[]string{"merge " + a}, false},
		"merge":                      {[]string{good, "a later note"}, true},
		"merge after changes":        {[]string{rec(a, "main", "merge after changes")}, false},
		"after a review elsewhere":   {[]string{good, rec(b, "main", "shrink")}, true},
		"the newest one counts":      {[]string{good, rec(a, "main", "shrink")}, false},
		"another tree":               {[]string{rec(b, "main", "merge")}, false},
		"another base":               {[]string{rec(a, "release", "merge")}, false},
		"a newer version in between": {[]string{good, strings.Replace(good, "v1 ", "v2 ", 1)}, false},
		"broken":                     {[]string{good, recordPrefix + "{"}, false},
	} {
		got, ok := FindPass(tc.notes, a, "main")
		if ok != tc.want || ok && got.String() != good {
			t.Errorf("%s: %+v %v, want %v", name, got, ok, tc.want)
		}
	}
}

// A record that lacks a field is no review, and it hides the older ones.
func TestFindPass_EveryFieldIsNeeded(t *testing.T) {
	good := Record{Number: 7, URL: "u", Verdict: Verdict{Result: "merge"}, Reviewer: "codex", Base: "main", Commit: "c1", Tree: "t1", Run: "r1"}.String()
	for _, field := range []string{`"pr":7,`, `"url":"u",`, `"verdict":"merge",`, `"blocking":0,`, `"reviewer":"codex",`, `"base":"main",`, `"commit":"c1",`, `"tree":"t1",`, `,"run":"r1"`} {
		if _, ok := FindPass([]string{good}, "t1", "main"); !ok {
			t.Fatalf("the complete record does not pass: %s", good)
		}
		note := strings.Replace(good, field, "", 1)
		if note == good {
			t.Fatalf("%s is not in %s", field, good)
		}
		if got, ok := FindPass([]string{good, note}, "t1", "main"); ok {
			t.Errorf("without %s: %+v passes", field, got)
		}
	}
}

// The form is a contract with records that are stored already.
func TestRecord_TheStoredForm(t *testing.T) {
	const stored = `Principal review v1 {"pr":7,"url":"u","verdict":"merge","blocking":0,"reviewer":"codex","base":"main","commit":"c1","tree":"t1","run":"r1"}`
	got, ok := FindPass([]string{stored}, "t1", "main")
	if !ok || got.String() != stored {
		t.Errorf("read %+v (%v), written back %s", got, ok, got)
	}
}
