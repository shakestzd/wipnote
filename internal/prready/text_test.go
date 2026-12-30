package prready

import (
	"strings"
	"testing"
)

func TestCheck_AChangelogLineInAReleasedSection(t *testing.T) {
	heading := "## [Unreleased]\n\n## [1.1.0]\n"
	for name, tc := range map[string]struct{ old, new, where string }{
		"an old release":                 {"- first\n", "- first\n- mine\n", "CHANGELOG.md:12"},
		"an old release with a new name": {"## [1.0.0]\n\n### Added\n", "## [1.0.0] - 2026-01-02\n\n### Added\n- mine\n", "CHANGELOG.md:11"},
		"a release of this branch":       {"## [Unreleased]\n", heading + "\n### Fixed\n- late\n", ""},
		"a release that only renames":    {"## [Unreleased]\n", heading, "none"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("CHANGELOG.md", strings.Replace(releasedLog, tc.old, tc.new, 1))
			f.commit("edit the log")
			got := Check(f.input())
			switch tc.where {
			case "none":
				if len(got) != 0 {
					t.Fatalf("findings %+v, want none", got)
				}
			case "": // the lower heading and the entry are both new under 1.1.0
				if len(got) == 0 || got[0].Rule != RuleChangelog || !strings.Contains(got[0].Reason, "1.1.0") {
					t.Fatalf("findings %+v, want the new section named", got)
				}
			default:
				only(t, got, RuleChangelog, tc.where, "1.0.0")
			}
		})
	}
}

const (
	itemID   = "feat-11111111"
	homePath = "/home/" + "alice/x"
	leaked   = "AKIA" + "ABCDEFGHIJKLMNOP"
)

// Each kind of private text is refused in each place.
func TestCheck_PrivateText(t *testing.T) {
	for _, kind := range []struct{ rule, text string }{{RuleItemID, itemID}, {RuleHome, homePath}, {RuleSecret, leaked}} {
		for place, set := range map[string]func(fixture, *Input){
			"commit": func(f fixture, in *Input) {
				f.write("b.go", "package a\n")
				f.commit("add b\n\nsee " + kind.text)
				in.Branch = f.read()
			},
			"branch name": func(f fixture, in *Input) { in.Branch.Name = "x/" + kind.text },
			"title":       func(f fixture, in *Input) { in.Title = kind.text },
			"description": func(f fixture, in *Input) { in.Body += kind.text },
			"override":    func(f fixture, in *Input) { in.Reasons = []string{kind.text} },
			"b.go:2": func(f fixture, in *Input) {
				f.write("b.go", "package a\n// "+kind.text+"\n")
				f.commit("add b")
				in.Branch = f.read()
			},
		} {
			t.Run(kind.rule+" in "+place, func(t *testing.T) {
				f := newFixture(t)
				f.write("z.go", "package a\n")
				f.commit("add z")
				in := f.input()
				set(f, &in)
				only(t, Check(in), kind.rule, place)
			})
		}
	}
}

// In a test file an invented id passes and one that the store holds does not.
// A home path or a credential counts everywhere.
func TestCheck_InventedTextInTestFiles(t *testing.T) {
	for _, path := range []string{"b_test.go", "testdata/b.txt"} {
		f := newFixture(t)
		f.write(path, itemID+"\n")
		f.commit("add b")
		in := f.input()
		if got := Check(in); len(got) != 0 {
			t.Fatalf("%s: findings %+v, want none", path, got)
		}
		in.KnownID = func(text string) string {
			if strings.Contains(text, itemID) {
				return itemID
			}
			return ""
		}
		only(t, Check(in), RuleItemID, itemID, path+":1")
		for rule, text := range map[string]string{RuleHome: homePath, RuleSecret: leaked} {
			f.write(path, text+"\n")
			f.git("add", "-A")
			f.git("commit", "-q", "--amend", "-m", "add b")
			only(t, Check(f.input()), rule, path+":1")
		}
	}
}

func TestCheck_Description(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	in := f.input()
	for _, s := range defaultSections {
		in.Body = strings.Replace(goodBody, "## "+s+"\n", "", 1)
		only(t, Check(in), RuleSections, s)
		in.Body = strings.Replace(goodBody, "## "+s+"\ntext\n", "## "+s+"\n<!-- fill in -->\n", 1)
		only(t, Check(in), RuleSections, s)
	}
	in.Body = strings.ToUpper(goodBody)
	if got := Check(in); len(got) != 0 {
		t.Errorf("findings %+v for headings in another case", got)
	}
	in.Body = "```\n" + goodBody + "```\n"
	if got := Check(in); len(got) != len(defaultSections) {
		t.Errorf("headings in a code block counted: %+v", got)
	}
}

func TestCheck_TheRepositorysOwnTemplate(t *testing.T) {
	f := newFixture(t)
	f.git("checkout", "-q", "main")
	f.write(".github/pull_request_template.md", "<!-- ## Not this -->\n## Summary\n\n### Tests\n")
	f.commit("add a template")
	f.git("checkout", "-q", "-B", "topic")
	f.write("b.go", "package a\n")
	f.commit("add b")
	in := f.input()
	in.Body = "## Summary\n### Tests\nran them\n"
	if got := Check(in); len(got) != 0 {
		t.Fatalf("findings %+v, want none", got)
	}
	in.Body = "## Summary\nx\n"
	only(t, Check(in), RuleSections, "Tests")
}
