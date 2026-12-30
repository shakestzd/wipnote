package webcache

import (
	"os"
	"sort"
	"strings"

	"github.com/shakestzd/wipnote/internal/textmatch"
)

// Hit is one cached page that matches a search, with the line that matches best.
type Hit struct {
	Entry   Entry  `json:"entry"`
	Score   int    `json:"score"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

// Find searches the cached pages for the words of query. A page matches when
// its title, address, recorded queries and text hold every word. Title and
// query matches count more than text matches.
func (s Store) Find(query string, limit int) ([]Hit, error) {
	terms := textmatch.Terms(query)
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
		doc := textmatch.Doc{Head: e.Title + " " + e.URL, Note: strings.Join(e.Queries, " "), Text: string(text)}
		if hit, ok := textmatch.Match(doc, terms); ok {
			hits = append(hits, Hit{Entry: e, Score: hit.Score, Line: hit.Line, Snippet: hit.Snippet})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}
