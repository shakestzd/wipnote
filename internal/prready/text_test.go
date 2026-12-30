package prready

import (
	"fmt"
	"slices"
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
// So does a home path of the user, and an invented token is a notice.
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
		f.write(path, homePath+"\n"+leaked+"\n")
		f.git("add", "-A")
		f.git("commit", "-q", "--amend", "-m", "add b")
		only(t, Check(f.input()), RuleHome, path+":1")
		notice(t, f.input(), path, "[credential] line 2")
	}
}

// notice fails unless in has one notice line, which holds each word.
func notice(t *testing.T, in Input, words ...string) string {
	t.Helper()
	got := NoticeLines(Notices(in))
	if len(got) != 1 {
		t.Fatalf("notices %q, want one line", got)
	}
	for _, w := range words {
		if !strings.Contains(got[0], w) {
			t.Errorf("notice %q does not name %q", got[0], w)
		}
	}
	return got[0]
}

// keyLines are a private key with a body, built from parts.
var keyLines = "-----BEGIN PRIVATE" + " KEY-----\n" + strings.Repeat("MIIEpAIBAAKCAQEA", 4) + "\n"

// What the check cannot be sure of refuses nothing.
func TestCheck_AnUnsureMatchIsANotice(t *testing.T) {
	for name, tc := range map[string]struct{ file, text, rule, line string }{
		"another home folder":  {"b.go", "// /Users/" + "ann/x\n", RuleHome, "line 1"},
		"prose before a colon": {"b.md", "The\nkey: it opens the door\n", RuleSecret, "line 2"},
		"a made-up password":   {"b.go", "password=hunter2\n", RuleSecret, "line 1"},
		"a regular expression": {"b.go", "token: `gh[pousr]_[A-Za-z0-9]{20,}`\n", RuleSecret, "line 1"},
		"an invented token":    {"b_test.go", leaked + "\n", RuleSecret, "line 1"},
		"a key of a test":      {"testdata/a.pem", keyLines, RuleSecret, "line 1"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write(tc.file, tc.text)
			f.commit("add b")
			in := f.input()
			if got := Check(in); len(got) != 0 {
				t.Errorf("findings %+v, want none", got)
			}
			got := notice(t, in, tc.file, "["+tc.rule+"]", tc.line)
			if strings.Contains(got, "hunter2") || strings.Contains(got, leaked) || strings.Contains(got, "MIIE") {
				t.Errorf("the notice shows the value: %q", got)
			}
			in.Off = []string{tc.rule}
			if got := Notices(in); len(got) != 0 {
				t.Errorf("a rule that is off gives %+v", got)
			}
		})
	}
}

func TestCheck_ACertainCredential(t *testing.T) {
	for name, text := range map[string]string{
		"a token after a key word": "token = \"" + leaked + "\"\n",
		"a private key":            keyLines,
		"a key in code":            "var k = `" + keyLines + "`\n",
	} {
		f := newFixture(t)
		f.write("b.go", "package a\n"+text)
		f.commit("add b")
		t.Log(name)
		only(t, Check(f.input()), RuleSecret, "b.go:2")
		if got := Notices(f.input()); len(got) != 0 {
			t.Errorf("notices %+v, want none", got)
		}
	}
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b\n\n" + keyLines)
	only(t, Check(f.input()), RuleSecret, "the message of commit")
}

// No finding, and no notice, shows the user's own home folder, also not in the
// name of a file or another rule's reason.
func TestCheck_NeverPrintsTheOwnHome(t *testing.T) {
	f := newFixture(t)
	own := strings.TrimSuffix(homePath, "/x")
	f.write("docs"+own+"/b.go", "// "+own+"\n// "+homePath+"\nkey: b\n")
	f.commit("fixup! see " + homePath)
	in := f.input()
	got := Check(in)
	if len(ofRule(got, RuleHome)) != 3 || len(ofRule(got, RuleFix)) != 1 { // the message, the lines, the name
		t.Errorf("findings %+v", got)
	}
	if text := fmt.Sprintf("%+v%q", got, NoticeLines(Notices(in))); strings.Contains(text, own) {
		t.Errorf("the own home is shown:\n%s", text)
	}
}

// A file is there once, with its rules and line numbers. What is not in a file
// has a line each.
func TestNoticeLines(t *testing.T) {
	f := newFixture(t)
	bob := "/home/" + "bob/x"
	text := bob + "\n\n" + bob + "\npassword=x\n" + strings.Repeat(bob+"\n", 4)
	f.write("b.go", text)
	f.commit("add b")
	f.write("b.go", text+"secret=y\n")
	f.write("docs"+bob, "token=z\n")
	f.commit("more")
	in := f.input()
	in.Title = "password=x"
	want := []string{
		"b.go - [home-path] line 1, 3, 5, 6, 7 and 1 more; [credential] line 4, 9",
		"docs" + bob + " - [home-path] its name; [credential] line 1",
		"the title - [credential]",
	}
	if got := NoticeLines(Notices(in)); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Where nobody reads the change before it is public, only home paths are notices.
func TestCheck_WithNoReader(t *testing.T) {
	f := newFixture(t)
	f.write("b_test.go", "// /home/"+"bob/x\npassword=hunter2\n"+leaked+"\n")
	f.commit("add b")
	in := f.input()
	in.NoReader = true
	only(t, Check(in), RuleSecret, "b_test.go:2", "1 more line")
	notice(t, in, "b_test.go", "[home-path] line 1")
}

// A rebase changes the text around a key in a commit message, and not the key.
func TestGrown_AKeyInAMessageAcrossARebase(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b\n\n" + keyLines)
	in := f.input()
	before := Check(in)
	only(t, before, RuleSecret, "the message of commit")
	f.git("commit", "-q", "--amend", "--no-edit", "--date=2020-01-01T00:00:00Z")
	in.Branch = f.read()
	if got := Grown(before, Check(in)); len(got) != 0 {
		t.Errorf("new findings %+v, want none", got)
	}
}

// A token that moves out of a test file is one more certain credential.
func TestGrown_OutOfATestFile(t *testing.T) {
	f := newFixture(t)
	f.write("b_test.go", leaked+"\n")
	f.commit("add b")
	in := f.input()
	before := Check(in)
	f.git("mv", "b_test.go", "b.go")
	f.commit("move b")
	in.Branch = f.read()
	only(t, ofRule(Grown(before, Check(in)), RuleSecret), RuleSecret, "b.go:1")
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
