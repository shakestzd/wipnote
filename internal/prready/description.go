package prready

import (
	"regexp"
	"strings"
)

// defaultSections are what a description needs when the repository has no
// pull request template of its own.
var defaultSections = []string{"What and why", "Risk tier", "Proof it works", "AI involvement", "Where to look", "How to revert"}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	heading     = regexp.MustCompile(`^(#{1,6})\s+(.+?)[\s#:]*$`)
	fence       = regexp.MustCompile("^\\s{0,3}(```|~~~)")
)

// section is one heading of a Markdown text. filled reports text below it,
// its deeper headings included.
type section struct {
	level  int
	title  string
	filled bool
}

func sectionsOf(markdown string) []section {
	var out []section
	fenced := false
	for _, line := range strings.Split(htmlComment.ReplaceAllString(markdown, ""), "\n") {
		line = strings.TrimRight(line, "\r")
		if fence.MatchString(line) {
			fenced = !fenced
		} else if m := heading.FindStringSubmatch(line); m != nil && !fenced {
			out = append(out, section{level: len(m[1]), title: m[2]})
			continue
		}
		if strings.TrimSpace(line) != "" {
			fill(out)
		}
	}
	return out
}

// fill marks the last section and the ones it sits in.
func fill(all []section) {
	level := 7
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].level < level {
			all[i].filled, level = true, all[i].level
		}
	}
}

// wantedSections are those of the repository's own template, if it has one.
func wantedSections(b Branch) []string {
	if !b.HasTemplate {
		return defaultSections
	}
	var want []string
	for _, s := range sectionsOf(b.Template) {
		want = append(want, s.title)
	}
	return want
}

func missingSections(in Input) []Finding {
	filled := map[string]bool{}
	for _, s := range sectionsOf(in.Body) {
		filled[strings.ToLower(s.title)] = filled[strings.ToLower(s.title)] || s.filled
	}
	var out []Finding
	for _, title := range wantedSections(in.Branch) {
		if !filled[strings.ToLower(title)] {
			out = append(out, Finding{Reason: "the description has no text under the section " + title,
				Fix: "add \"## " + title + "\" with its text to the --body-file and run wipnote pr open again", hits: about(title)})
		}
	}
	return out
}
