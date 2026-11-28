package webcache

import (
	"os"
	"sort"
	"strings"
)

// Hit is one cached page that matches a search, with the line that matches best.
type Hit struct {
	Entry   Entry  `json:"entry"`
	Score   int    `json:"score"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

// snippetMax is the most characters of a matching line a Hit carries.
const snippetMax = 200

// Find searches the cached pages for the words of query. A page matches when
// its title, address, recorded queries and text hold every word. Title and
// query matches count more than text matches.
func (s Store) Find(query string, limit int) ([]Hit, error) {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return nil, nil
	}
	entries, err := s.List()
	if err != nil {
		return nil, err
	}
	var hits []Hit
	for _, e := range entries {
		text, err := os.ReadFile(s.PagePath(&e))
		if err != nil {
			continue
		}
		if hit, ok := match(e, strings.ToLower(string(text)), string(text), terms); ok {
			hits = append(hits, hit)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// match scores one page against the terms. ok is false when a term is missing.
func match(e Entry, lower, text string, terms []string) (Hit, bool) {
	head := strings.ToLower(e.Title + " " + e.URL)
	asked := strings.ToLower(strings.Join(e.Queries, " "))
	score := 0
	for _, term := range terms {
		inHead, inAsked, inText := strings.Count(head, term), strings.Count(asked, term), strings.Count(lower, term)
		if inHead+inAsked+inText == 0 {
			return Hit{}, false
		}
		score += 10*inHead + 5*inAsked + min(inText, 20)
	}
	line, snippet := bestLine(text, terms)
	return Hit{Entry: e, Score: score, Line: line, Snippet: snippet}, true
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
