// Package textmatch scores one text against the words of a search and picks the
// line that matches best. Each search command brings its own documents.
package textmatch

import "strings"

// snippetMax is the most characters of a matching line a Hit carries.
const snippetMax = 200

// Doc is one searchable thing. A match in Head counts most, then one in Note,
// then one in Text.
type Doc struct{ Head, Note, Text string }

// Hit is how well a Doc matches, with its best line. Line is 1-based, and 0
// when no line of Text holds a word.
type Hit struct {
	Score   int
	Line    int
	Snippet string
}

// Terms splits a query into the words Match takes.
func Terms(query string) []string { return strings.Fields(strings.ToLower(query)) }

// Match scores d against the terms. ok is false when a term is missing from d,
// or when there are no terms.
func Match(d Doc, terms []string) (hit Hit, ok bool) {
	head, note, text := strings.ToLower(d.Head), strings.ToLower(d.Note), strings.ToLower(d.Text)
	for _, term := range terms {
		inHead, inNote, inText := strings.Count(head, term), strings.Count(note, term), strings.Count(text, term)
		if inHead+inNote+inText == 0 {
			return Hit{}, false
		}
		hit.Score += 10*inHead + 5*inNote + min(inText, 20)
	}
	hit.Line, hit.Snippet = bestLine(d.Text, terms)
	return hit, len(terms) > 0
}

// bestLine is the line that holds the most of the terms, with its 1-based number.
func bestLine(text string, terms []string) (int, string) {
	best, bestCount, bestText := 0, 0, ""
	for i, line := range strings.Split(text, "\n") {
		lower := strings.ToLower(line)
		count := 0
		for _, term := range terms {
			if strings.Contains(lower, term) {
				count++
			}
		}
		if count > bestCount {
			best, bestCount, bestText = i+1, count, strings.TrimSpace(line)
		}
	}
	if runes := []rune(bestText); len(runes) > snippetMax {
		bestText = string(runes[:snippetMax]) + "…"
	}
	return best, bestText
}
