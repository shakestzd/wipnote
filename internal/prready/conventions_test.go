package prready

import (
	"slices"
	"strings"
	"testing"
)

// withRules is a fixture whose base states rules in file.
func withRules(t *testing.T, file, text string) fixture {
	t.Helper()
	f := newFixture(t)
	f.git("checkout", "-q", "main")
	f.write(file, "# Rules\n\n"+text+"\n")
	f.commit("state the rules")
	f.git("checkout", "-q", "-B", "topic")
	return f
}

func TestConventions_ReadFromTheRepositorysOwnLine(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"plain":            {"Prefix every commit: feat:, fix: or docs:", []string{"feat:", "fix:", "docs:"}},
		"a bold list item": {"- **Prefix every commit:** `feat:` for behavior, `tidy:` for structure.", []string{"feat:", "tidy:"}},
		"no colon":         {"1. Prefix every commit: `[core]` or `[ui]`", []string{"[core]", "[ui]"}},
		"prose alone":      {"Prefix every commit: say what kind it is", nil},
		"a placeholder":    {"Prefix every commit: `<type>:`", nil},
		"a code block":     {"```\nPrefix every commit: feat:\n```", nil},
		"another sentence": {"We do not say Prefix every commit: feat:", nil},
	} {
		if got := conventionsIn(tc.text).Prefixes; !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	for text, want := range map[string]bool{
		"Never force-push.": true, "- **Never force-push** a branch under review": true,
		"Never force-push to main.": false, "You may force-push": false,
	} {
		if got := conventionsIn(text).NoForcePush; got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestCheck_ACommitPrefix(t *testing.T) {
	for _, file := range conventionFiles {
		f := withRules(t, file, "Prefix every commit: `feat:`, `fix:`")
		for i, subject := range []string{"feat: a", "fix(x)!: b", "feature: c", "d"} {
			f.write(string(rune('a'+i))+".go", "package a\n")
			f.commit(subject)
		}
		got := ofRule(Check(f.input()), RulePrefix)
		if len(got) != 2 || !strings.Contains(got[0].Reason, "feature: c") || !strings.Contains(got[1].Reason, `"d"`) {
			t.Errorf("%s: findings %+v, want the last two commits", file, got)
		}
	}
}

// The base states the rules, so a branch cannot drop the one it breaks.
func TestCheck_ABranchDoesNotChangeItsRules(t *testing.T) {
	f := withRules(t, "AGENTS.md", "Prefix every commit: feat:")
	f.write("AGENTS.md", "# Rules\n")
	f.commit("no more rules")
	only(t, Check(f.input()), RulePrefix, "no more rules")
}

func TestCheck_AChangelogEntryInEachCommit(t *testing.T) {
	f := withRules(t, "AGENTS.md", "Log every change: one line in CHANGELOG.md")
	entry := func(lines string) {
		f.write("CHANGELOG.md", strings.Replace(releasedLog, "- next\n", "- next\n"+lines, 1))
	}
	f.write("a.go", "package a\n")
	entry("- a\n")
	f.commit("add a")
	f.write("b.go", "package a\n")
	entry("- a\n- b\n")
	f.commit("add b")
	if got := Check(f.input()); len(got) != 0 {
		t.Fatalf("findings %+v: the changelog may be in every commit", got)
	}
	f.write("c.go", "package a\n")
	sha := f.commit("add c")
	only(t, Check(f.input()), RuleLogged, sha, "add c")
}

func TestCheck_StructureComesBeforeBehavior(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package a\n")
	f.commit("tidy: split a")
	f.write("b.go", "package a\n")
	behavior := f.commit("feat: add b")
	if got := Check(f.input()); len(got) != 0 {
		t.Fatalf("findings %+v, want none", got)
	}
	f.write("c.go", "package a\n")
	late := f.commit("tidy(c): move c")
	only(t, Check(f.input()), RuleStructure, behavior, late)
}

func TestCheck_AMergeWithChangesMadeByHand(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.merge("merge main")
	if got := Check(f.input()); len(got) != 0 {
		t.Fatalf("findings %+v for git's own merge", got)
	}
	f.write("base.go", "package changed\n")
	f.git("commit", "-q", "-a", "--amend", "--no-edit")
	only(t, Check(f.input()), RuleMerge, "base.go")
}
