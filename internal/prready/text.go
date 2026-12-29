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
	commit  *Commit     // that has it in a file, else nil
	lines   []AddedLine // of one file, or a single one with no path
	fix     string
	fixture bool // a test file
	store   bool // wipnote's own record
	touches []string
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
	for i, c := range b.Commits {
		message := text("the message of "+b.name(c.SHA), c.Raw, rewordCommand(b, c.SHA))
		message.store, message.touches = c.storeOnly(), []string{c.SHA}
		out = append(out, message)
		for _, f := range c.Files {
			fix := fmt.Sprintf("%s  # mark %s edit, clean %s, then git commit -a --amend && git rebase --continue",
				rebaseCommand(b), short(c.SHA), usage.ShellQuote(f.Path))
			if c.SHA == b.Staged {
				fix = "clean " + usage.ShellQuote(f.Path) + ", stage it and commit again"
			}
			p := place{where: b.name(c.SHA), commit: &b.Commits[i], lines: f.Added, fix: fix, fixture: isFixture(f.Path), store: inStore(f.Path),
				touches: []string{c.SHA}}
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

// match is a text that a rule refuses, and how its finding describes it.
type match struct{ content, what string }

type finder func(in Input, p place, s string) []match

// added counts what find names in the names and lines that a change of files
// adds, less what it takes away. So a renamed file adds nothing.
func (find finder) added(in Input, files []filePatch) map[string]int {
	out := map[string]int{}
	for _, f := range files {
		count := func(s string, by int) {
			for _, m := range find(in, place{fixture: isFixture(f.Path), store: inStore(f.Path)}, s) {
				out[contentID(m.content)] += by
			}
		}
		for _, l := range f.Added {
			count(l.Text, 1)
		}
		for _, s := range f.Removed {
			count(s, -1)
		}
		if f.New {
			count(f.Path, 1)
		}
		if f.Gone {
			count(f.Path, -1)
		}
	}
	return out
}

// privateText is the rule that refuses what find names in any place. A place
// is one finding, at its first such line. What a commit only moved is in the
// finding's reason, and is no hit.
func privateText(find finder) func(Input) []Finding {
	return func(in Input) []Finding {
		var out []Finding
		files := find.added(in, in.Branch.Files)
		var commit *Commit
		var left map[string]int // what the commit adds and no hit stands for yet
		for _, p := range places(in) {
			if p.commit != nil && p.commit != commit {
				commit, left = p.commit, find.added(in, p.commit.Files)
			}
			all := find.hits(in, p)
			if len(all) == 0 {
				continue
			}
			f := Finding{Reason: summary(all), Fix: p.fix, Touches: p.touches}
			for _, h := range all {
				if p.commit != nil {
					if left[h.id]--; left[h.id] < 0 {
						continue
					}
				}
				h.files = files[h.id]
				f.hits = append(f.hits, h)
			}
			out = append(out, f)
		}
		return out
	}
}

func (find finder) hits(in Input, p place) []hit {
	var out []hit
	for _, l := range p.lines {
		for _, m := range find(in, p, l.Text) {
			reason := p.where + " holds " + m.what
			if l.Line > 0 {
				reason = fmt.Sprintf("%s:%d in %s", l.Path, l.Line, reason)
			}
			out = append(out, hit{id: contentID(m.content), reason: reason, line: l.Line})
		}
	}
	return out
}

func itemIDIn(in Input, p place, s string) []match {
	first := gitlink.IDIn
	if p.fixture {
		first = in.KnownID
	}
	if p.store && in.StoreIDs || first == nil {
		return nil
	}
	var out []match
	for id := first(s); id != ""; id = first(s) {
		out = append(out, match{strings.ToLower(id), "a wipnote item id (" + id + ")"})
		s = s[regexp.MustCompile("(?i)" + regexp.QuoteMeta(id)).FindStringIndex(s)[1]:]
	}
	return out
}

func homePathIn(_ Input, _ place, s string) []match {
	var out []match
	for _, path := range hostpath.Find(s) {
		out = append(out, match{path, "a home folder path (" + path + ")"})
	}
	return out
}

func credentialIn(_ Input, _ place, s string) []match {
	var out []match
	for _, value := range credentials(s) {
		out = append(out, match{value, "text that looks like a credential"})
	}
	return out
}

// credentials are the values that the scanner matches in s. It only masks
// them, so they are what stands in s in the place of each mask.
func credentials(s string) []string {
	if !secretscan.Match([]byte(s)) {
		return nil
	}
	kept := strings.Split(secretscan.Redact(s), secretscan.Mask)
	rest := s[len(kept[0]):]
	var out []string
	for i, text := range kept[1:] {
		end := strings.Index(rest, text)
		if i == len(kept)-2 {
			end = len(rest) - len(text)
		}
		if value := rest[:end]; value != secretscan.Mask { // s can hold a mask of its own
			out = append(out, value)
		}
		rest = rest[end+len(text):]
	}
	if out == nil {
		out = []string{secretscan.Mask}
	}
	return out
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
					Fix: "move the line under Unreleased, then " + amendFile(in.Branch, file.Path), hits: about(strings.TrimSpace(added[i+1])),
					Touches: lastToChange(in.Branch, file.Path)})
			}
		}
	}
	return out
}
