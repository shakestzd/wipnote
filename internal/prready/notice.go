package prready

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// maxNoticeLines is how many line numbers a notice names for one rule.
const maxNoticeLines = 5

// noticed is what one rule matches in one place. Line 0 is the place's name, or
// a text without lines.
type noticed struct {
	rule   string
	inFile bool
	lines  []int
}

// NoticeLines sums up notices for a reader, with one line for each file, title
// or other text: its rules and the numbers of its lines. The help says why a
// rule is not sure. No line has the matched value of a credential.
func NoticeLines(notices []Finding) []string {
	var out, order []string
	places := map[string][]*noticed{}
	for _, f := range notices {
		if len(f.shown) == 0 { // about the branch, not about a text
			out = append(out, secretscan.Redact("["+f.Rule+"] "+f.Reason))
		}
		for _, h := range f.shown {
			place := cmp.Or(h.file, h.where)
			if places[place] == nil {
				order = append(order, place)
			}
			i := slices.IndexFunc(places[place], func(n *noticed) bool { return n.rule == f.Rule })
			if i < 0 {
				i = len(places[place])
				places[place] = append(places[place], &noticed{rule: f.Rule, inFile: h.file != ""})
			}
			n := places[place][i]
			n.lines = append(n.lines, h.line)
		}
	}
	for _, place := range order {
		var rules []string
		for _, n := range places[place] {
			rules = append(rules, n.String())
		}
		out = append(out, secretscan.Redact(place+" - "+strings.Join(rules, "; "))) // a name can hold the credential
	}
	return out
}

func (n *noticed) String() string {
	out := "[" + n.rule + "]"
	if !n.inFile {
		return out
	}
	slices.Sort(n.lines)
	lines := slices.Compact(n.lines)
	if lines[0] == 0 {
		out, lines = out+" its name", lines[1:]
		if len(lines) == 0 {
			return out
		}
		out += ","
	}
	shown := lines[:min(len(lines), maxNoticeLines)]
	out += " line " + strings.ReplaceAll(strings.Trim(fmt.Sprint(shown), "[]"), " ", ", ")
	if more := len(lines) - len(shown); more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}
