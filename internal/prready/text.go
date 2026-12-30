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
	file    string      // that has it, or whose name it is
	commit  *Commit     // that has it in a file, else nil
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
	for i, c := range b.Commits {
		message := text("the message of commit "+short(c.SHA), c.Raw, fmt.Sprintf("%s  # mark %s reword", rebaseCommand(b), short(c.SHA)))
		message.store = len(c.Files) > 0 && !slices.ContainsFunc(c.Files, func(f filePatch) bool { return !inStore(f.Path) })
		out = append(out, message)
		for _, f := range c.Files {
			fix := fmt.Sprintf("%s  # mark %s edit, clean %s, then git commit -a --amend && git rebase --continue",
				rebaseCommand(b), short(c.SHA), usage.ShellQuote(f.Path))
			p := place{where: "commit " + short(c.SHA), file: f.Path, commit: &b.Commits[i], lines: withKeys(f.Added), fix: fix,
				fixture: isFixture(f.Path), store: inStore(f.Path)}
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

// withKeys puts each private key in lines on the one line where it starts.
func withKeys(lines []AddedLine) []AddedLine {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
	}
	out := slices.Clone(lines)
	for i, text := range secretscan.JoinKeys(texts) {
		out[i].Text = text
	}
	return out
}

// match is a text that a rule finds, and how its finding describes it. One that
// is not certain is a notice.
type match struct {
	content, what string
	certain       bool
}

// id keeps certain and unsure matches of one content apart, so that a token
// that moves out of a test file is new.
func (m match) id() string {
	if m.certain {
		return contentID(m.content)
	}
	return contentID("unsure\x00" + m.content)
}

type finder func(in Input, p place, s string) []match

// added counts what find names in the names and lines that a change of files
// adds, less what it takes away. So a renamed file adds nothing.
func (find finder) added(in Input, files []filePatch) map[string]int {
	out := map[string]int{}
	for _, f := range files {
		count := func(s string, by int) {
			for _, m := range find(in, place{fixture: isFixture(f.Path), store: inStore(f.Path)}, s) {
				out[m.id()] += by
			}
		}
		for _, l := range withKeys(f.Added) {
			count(l.Text, 1)
		}
		for _, s := range secretscan.JoinKeys(f.Removed) {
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
// is one finding, at its first such line, and one notice for the matches that
// are not certain. What a commit only moved is in the reason, and is no hit.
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
			certain, unsure := find.hits(in, p)
			for _, all := range [][]hit{certain, unsure} {
				if len(all) == 0 {
					continue
				}
				f := Finding{Reason: summary(all), Fix: p.fix, shown: all, notice: !all[0].certain}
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
		}
		return out
	}
}

func (find finder) hits(in Input, p place) (certain, unsure []hit) {
	where, file := hideHome(p.where), hideHome(p.file)
	for _, l := range p.lines {
		for _, m := range find(in, p, l.Text) {
			h := hit{id: m.id(), reason: where + " holds " + m.what, line: l.Line, file: file, where: where, certain: m.certain}
			if l.Line > 0 {
				h.reason = fmt.Sprintf("%s:%d in %s", file, l.Line, h.reason)
			}
			if m.certain {
				certain = append(certain, h)
			} else {
				unsure = append(unsure, h)
			}
		}
	}
	return certain, unsure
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
		out = append(out, match{strings.ToLower(id), "a wipnote item id (" + id + ")", true})
		s = s[regexp.MustCompile("(?i)" + regexp.QuoteMeta(id)).FindStringIndex(s)[1]:]
	}
	return out
}

func homePathIn(_ Input, _ place, s string) []match {
	n, others := hostpath.Own(s)
	out := slices.Repeat([]match{{"~", "the home folder path of the user who runs the check", true}}, n)
	for _, path := range hostpath.Find(others) {
		out = append(out, match{path, "a home folder path of somebody else, or an invented one (" + path + ")", false})
	}
	return out
}

func hideHome(s string) string {
	_, s = hostpath.Own(s)
	return s
}

func credentialIn(in Input, p place, s string) []match {
	var out []match
	add := func(value string) {
		m := match{value, "text that looks like a credential, in no known token format", in.NoReader}
		if secretscan.Certain(value) {
			m.what, m.certain = "a credential in a known format", in.NoReader || !p.fixture
			if p.fixture {
				m.what += ", which a test file can invent"
			}
		}
		out = append(out, m)
	}
	for _, span := range secretscan.Spans(s) {
		add(strings.Join(strings.Fields(s[span[0]:span[1]]), " "))
	}
	if key := secretscan.PrivateKey(s); key != "" {
		add(key)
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
					Fix: "move the line under Unreleased, then " + amendFile(in.Branch, file.Path), hits: about(strings.TrimSpace(added[i+1]))})
			}
		}
	}
	return out
}
