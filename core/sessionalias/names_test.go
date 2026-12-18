package sessionalias

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	sidA = "abcd1111-1111-2222-3333-444455556666"
	sidB = "abcd2222-1111-2222-3333-444455556666"
)

func TestNameIsDeterministicAndShort(t *testing.T) {
	cases := []struct{ title, topic, role, want string }{
		{"Fix stop drafts", "ignored topic", "", "Fix stop drafts abcd"},
		{"", "tidy the docs", "", "tidy the docs abcd"},
		{"Fix stop drafts", "", "reviewer", "Fix stop drafts · reviewer abcd"},
		{"Name sessions on their own and backfill old ones", "", "", "Name sessions on their own and backfill old abcd"},
		{"two\nlines\there", "", "", "two lines here abcd"},
		{"", "", "reviewer", ""},
	}
	for _, c := range cases {
		for range 2 {
			got := Name(c.title, c.topic, c.role, sidA, nil)
			if got != c.want {
				t.Errorf("Name(%q,%q,%q) = %q, want %q", c.title, c.topic, c.role, got, c.want)
			}
			if utf8.RuneCountInString(got) > 48 {
				t.Errorf("%q is over 48 runes", got)
			}
		}
	}
	long := Name(strings.Repeat("é", 90), "", strings.Repeat("r", 40), sidA, nil)
	if utf8.RuneCountInString(long) > 48 || !strings.HasSuffix(long, " abcd") {
		t.Errorf("long inputs: %q", long)
	}
}

func TestNameGrowsSuffixWhenTaken(t *testing.T) {
	got := Name("Fix it", "", "", sidB, func(n string) bool { return n == "Fix it abcd" })
	if got != "Fix it abcd22" {
		t.Errorf("got %q", got)
	}
}

func TestTwoSessionsOnOneItemGetDifferentAliases(t *testing.T) {
	s, _ := newStore(t)
	ctx := Context{WorkItem: "feat-1", Title: "Fix it"}
	a, err := s.Assign(sidA, fixed(ctx))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Assign(sidB, fixed(ctx))
	if err != nil {
		t.Fatal(err)
	}
	if a.Alias != "Fix it abcd" || b.Alias != "Fix it abcd22" || !b.Collision {
		t.Errorf("a=%+v b=%+v", a, b)
	}
	again, err := s.Assign(sidB, fixed(ctx))
	if err != nil || again.Status != StatusUnchanged || again.Alias != b.Alias {
		t.Errorf("repeat: %+v err=%v", again, err)
	}
	if r, _, _ := s.Get(sidB); r.Revision != 1 || r.WorkItem != "feat-1" || r.Source != "auto" {
		t.Errorf("record: %+v", r)
	}
}

func TestAssignKeepsTheBetterContext(t *testing.T) {
	s, _ := newStore(t)
	step := func(ctx Context, want string) {
		t.Helper()
		if _, err := s.Assign(sidA, fixed(ctx)); err != nil {
			t.Fatal(err)
		}
		if r, _, _ := s.Get(sidA); r.Alias != want {
			t.Errorf("after %+v alias = %q, want %q", ctx, r.Alias, want)
		}
	}
	step(Context{Topic: "first prompt"}, "first prompt abcd")
	step(Context{Topic: "a later prompt"}, "first prompt abcd")
	step(Context{Topic: "Ingested title", Better: true}, "Ingested title abcd")
	step(Context{WorkItem: "feat-1", Title: "Fix it", Role: "coder"}, "Fix it · coder abcd")
	step(Context{Topic: "another title", Better: true}, "Fix it · coder abcd")
	step(Context{WorkItem: "feat-2", Title: "Next job"}, "Next job · coder abcd")
}

func TestCleanTopicDropsNamesThatSayNothing(t *testing.T) {
	cases := map[string]string{
		"wipnote-20261116-22.59.16":                   "",
		"20261116-22.59.16":                           "",
		"wipnote-20261116-22.59.16 · fix stop drafts": "fix stop drafts",
		"Fix it abcd":                                 "",
		"Fix it abcd1111":                             "",
		"Plain title":                                 "Plain title",
		"Investigate abcd1":                           "Investigate abcd1", // no name has a suffix of five
	}
	for in, want := range cases {
		if got := CleanTopic(in, sidA, "/src/wipnote"); got != want {
			t.Errorf("CleanTopic(%q) = %q, want %q", in, got, want)
		}
	}
}
