package slug

import (
	"strings"
	"unicode"
)

// TitleWidth is the most runes a session title or pane label keeps.
const TitleWidth = 48

// TitleSep separates the parts of a session name: the title of the work from
// the name its caller chose for the worker.
const TitleSep = " · "

// NameWidth is the most characters a worker or session name keeps, so a
// pane list or session list shows it whole (plan-28b4a7f6 slice 15).
const NameWidth = 32

// WorkerName is a worker's address (its mailbox and herdr agent name), not
// what a person reads in a session list, which is WorkTitle:
// "<item-id>-<slug of title>", lowercased and cut to NameWidth on a word
// boundary. A title with no slug gives the id alone; no id gives "", so a
// caller keeps whatever name it would have used without a work item.
func WorkerName(id, title string) string {
	id = Make(strings.TrimSpace(id), NameWidth)
	if id == "" {
		return ""
	}
	room := NameWidth - len(id) - 1
	if room <= 0 {
		return id
	}
	if s := Make(title, room); s != "" {
		return id + "-" + s
	}
	return id
}

// WorkTitle is what a person sees a session or pane called: the work item's
// title with its whitespace collapsed, cut to width runes (the last one an
// ellipsis when cut). The id says nothing about the work, so it appears only
// when there is no title. It is the rule behind Claude launch names and
// session titles, and the title part of herdr pane labels.
func WorkTitle(id, title string, width int) string {
	label := strings.Join(strings.Fields(title), " ")
	if label == "" {
		label = strings.TrimSpace(id)
	}
	if width > 0 {
		label = Truncate(label, width)
	}
	return label
}

// ChosenName is name when a caller chose it, and "" when it is the name
// WorkerName makes from the item, which only repeats the title beside it.
func ChosenName(name, id, title string) string {
	if name == WorkerName(id, title) {
		return ""
	}
	return name
}

// CutWords cuts s to at most width runes, ending on a whole word when s has a
// space to cut at. It marks no cut, unlike Truncate.
func CutWords(s string, width int) string {
	width = max(width, 0)
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	cut := string(r[:width])
	if !unicode.IsSpace(r[width]) {
		if i := strings.LastIndexFunc(cut, unicode.IsSpace); i > 0 {
			cut = cut[:i]
		}
	}
	return strings.TrimRightFunc(cut, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(".:;,!-·›", r)
	})
}
