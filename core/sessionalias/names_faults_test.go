package sessionalias

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/filelock"
)

func fixed(ctx Context) func() Context { return func() Context { return ctx } }

func TestNameSurvivesAnyIDLength(t *testing.T) {
	for _, n := range []int{1, 48, 200} {
		got := Name("Fix the drafts", "", "reviewer", strings.Repeat("a", n), nil)
		if got == "" || utf8.RuneCountInString(got) > 48 {
			t.Errorf("id of %d: %q", n, got)
		}
		taken := func(string) bool { return true }
		if got := Name("Fix the drafts", "", "", strings.Repeat("a", n), taken); got != "" {
			t.Errorf("id of %d with all names taken: %q", n, got)
		}
	}
}

func TestSuffixIsCutByRunes(t *testing.T) {
	got := Name("Fix it", "", "", "é日-本語9-rest", nil)
	if got != "Fix it é日本語" || !utf8.ValidString(got) {
		t.Errorf("got %q", got)
	}
}

func TestOnlyThisProjectsLaunchNameIsADefault(t *testing.T) {
	cases := map[string]bool{
		"wipnote-20261116-22.59.16":  true,
		"20261116-22.59.16":          true,
		"personal-20261116-22.59.16": false,
	}
	for title, want := range cases {
		if got := IsLaunchDefault(title, "/src/wipnote"); got != want {
			t.Errorf("IsLaunchDefault(%q) = %v", title, got)
		}
	}
}

func TestBoundedAssignGivesUpOnAHeldLock(t *testing.T) {
	s, dir := newStore(t)
	release, err := filelock.GuardStrict(dir + "/" + DirName + "/names")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	start := time.Now()
	_, err = s.Bounded(200*time.Millisecond).Assign(sidA, fixed(Context{Topic: "a topic"}))
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("err=%v after %s", err, time.Since(start))
	}
	if _, found, _ := s.Get(sidA); found {
		t.Error("a record was written without the lock")
	}
}

func TestStaleContextDoesNotOverwriteANewerOne(t *testing.T) {
	s, dir := newStore(t)
	current := Context{WorkItem: "feat-1", Title: "Old job"}
	reads := 0
	slow := func() Context {
		reads++
		got := current
		if reads == 1 { // another writer runs after this one has read
			current = Context{WorkItem: "feat-2", Title: "New job"}
			if _, err := NewStore(dir).Assign(sidA, fixed(current)); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	if _, err := s.Assign(sidA, slow); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := s.Get(sidA); r.Alias != "New job abcd" || r.WorkItem != "feat-2" {
		t.Errorf("stale write won: %+v", r)
	}
}
