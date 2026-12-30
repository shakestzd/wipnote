package prready

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/hostpath"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/core/usage"
)

// place is a text that the push or the pull request makes public.
type place struct {
	where   string
	lines   []AddedLine // of one file, or a single one with no path
	fix     string
	fixture bool // a test file
	store   bool // wipnote's own record
}

func text(where, content, fix string) place {
	return place{where: where, lines: []AddedLine{{Text: content}}, fix: fix}
}

// places lists every text that becomes public.
func places(in Input) []place {
	b := in.Branch
	out := []place{
		text("the branch name", b.Name, "git branch -m <new-name>"),
		text("the title", in.Title, "wipnote pr open --title <new title>"),
		text("the description", in.Body, "edit the --body-file and run wipnote pr open again"),
	}
	for _, reason := range in.Reasons {
		out = append(out, text("the reason of an --override", reason, "wipnote pr open --override <rule>=<new reason>"))
	}
	for _, c := range b.Commits {
		message := text("the message of commit "+short(c.SHA), c.Raw, fmt.Sprintf("%s  # mark %s reword", rebaseCommand(b), short(c.SHA)))
		message.store = len(c.Files) > 0 && !slices.ContainsFunc(c.Files, func(f filePatch) bool { return !inStore(f.Path) })
		out = append(out, message)
		for _, f := range c.Files {
			fix := fmt.Sprintf("%s  # mark %s edit, clean %s, then git commit -a --amend && git rebase --continue",
				rebaseCommand(b), short(c.SHA), usage.ShellQuote(f.Path))
			p := place{where: "commit " + short(c.SHA), lines: f.Added, fix: fix, fixture: isFixture(f.Path), store: inStore(f.Path)}
			out = append(out, p)
			if f.New {
				p.where, p.lines = "the name of "+f.Path+" in "+p.where, []AddedLine{{Text: f.Path}}
				out = append(out, p)
			}
		}
	}
	return out
}

// isFixture reports a file that may hold invented ids: a test file by name,
// or a file in a testdata or fixtures folder.
func isFixture(file string) bool {
	dirs := strings.Split(path.Dir(file), "/")
	return paths.IsTestFile(file) || slices.Contains(dirs, "testdata") || slices.Contains(dirs, "fixtures")
}

// privateText is the rule that refuses what find names in any place. A place
// is one finding, at its first such line.
func privateText(find func(Input, place, string) string) func(Input) []Finding {
	return func(in Input) []Finding {
		var out []Finding
		for _, p := range places(in) {
			hits, reason := 0, ""
			for _, l := range p.lines {
				what := find(in, p, l.Text)
				if what == "" {
					continue
				}
				if hits++; hits == 1 {
					reason = p.where + " holds " + what
					if l.Line > 0 {
						reason = fmt.Sprintf("%s:%d in %s", l.Path, l.Line, reason)
					}
				}
			}
			if hits > 1 {
				reason += fmt.Sprintf(", and so do %d more lines", hits-1)
			}
			if hits > 0 {
				out = append(out, Finding{Reason: reason, Fix: p.fix})
			}
		}
		return out
	}
}

func itemIDIn(in Input, p place, s string) string {
	if p.store && in.StoreIDs {
		return ""
	}
	id := gitlink.IDIn(s)
	if p.fixture && id != "" {
		id = ""
		if in.KnownID != nil {
			id = in.KnownID(s)
		}
	}
	if id == "" {
		return ""
	}
	return "a wipnote item id (" + id + ")"
}

func homePathIn(_ Input, _ place, s string) string {
	if found := hostpath.Find(s); len(found) > 0 {
		return "a home folder path (" + found[0] + ")"
	}
	return ""
}

func credentialIn(_ Input, _ place, s string) string {
	if secretscan.Match([]byte(s)) {
		return "text that looks like a credential"
	}
	return ""
}

// releaseHeading matches the second-level heading of a changelog section.
var releaseHeading = regexp.MustCompile(`^##\s+(.+?)\s*$`)

// changelogLines finds lines added in a section other than Unreleased. A
// rebase after a release puts them there with no conflict. A release itself
// passes, because it only adds the heading above lines that are there.
func changelogLines(in Input) []Finding {
	var out []Finding
	for _, file := range in.Branch.Changelogs {
		added := map[int]string{}
		for _, l := range file.Added {
			added[l.Line] = l.Text
		}
		section, released := "", false
		for i, line := range strings.Split(file.Text, "\n") {
			if m := releaseHeading.FindStringSubmatch(line); m != nil {
				section = m[1]
				released = !strings.Contains(strings.ToLower(section), "unreleased")
				continue
			}
			if released && strings.TrimSpace(added[i+1]) != "" {
				out = append(out, Finding{Reason: fmt.Sprintf("%s:%d is added under the release %s and not under Unreleased", file.Path, i+1, section),
					Fix: "move the line under Unreleased, then " + amendFile(in.Branch, file.Path)})
			}
		}
	}
	return out
}
