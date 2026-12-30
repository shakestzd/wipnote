package workshop

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/shakestzd/wipnote/internal/textmatch"
)

// Kinds of Hit.
const (
	KindWorkshop = "workshop"
	KindScratch  = "scratch"
)

// Scratch is one store's folder of saved scratch copies
// (<Dir>/<session>/files/...) and the project it belongs to.
type Scratch struct{ Project, Dir string }

// Hit is one workshop entry or one saved scratch copy that matches a search.
// File, Line and Snippet are the line that matches best; they are empty when
// only the name and purpose match.
type Hit struct {
	Kind    string `json:"kind"`
	Project string `json:"project"`
	Name    string `json:"name"`
	Purpose string `json:"purpose,omitempty"`
	Path    string `json:"path"` // the entry's folder, or the saved copy
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	Score   int    `json:"score"`
}

// Find searches the name, purpose and files of each entry in project, then the
// saved scratch copies, for the words of query. project "" means every project.
// An entry matches when it holds every word,
// in one file or across several. Workshop hits come first, and each group is
// in score order. limit 0 means all. The error names what could not be read;
// the hits beside it are good.
func (s Store) Find(query, project string, scratch []Scratch, limit int) ([]Hit, error) {
	terms := textmatch.Terms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	hits, err := s.findEntries(project, terms)
	saved, scratchErr := findScratch(scratch, terms)
	hits = append(byScore(hits), byScore(saved)...)
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, errors.Join(err, scratchErr)
}

func byScore(hits []Hit) []Hit {
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits
}

func (s Store) findEntries(project string, terms []string) ([]Hit, error) {
	list := s.List
	if project != "" {
		list = func() ([]Entry, error) { return s.ListProject(project) }
	}
	entries, err := list()
	hits, readErr := searchAll(entries, func(e Entry) ([]Hit, error) {
		files, err := readTexts(e.Path)
		m, ok := textmatch.Match(textmatch.Doc{Head: e.Name, Note: e.Purpose, Text: joinTexts(files)}, terms)
		if !ok {
			return nil, err
		}
		hit := Hit{Kind: KindWorkshop, Project: e.Project, Name: e.Name, Purpose: e.Purpose, Path: e.Path, Score: m.Score, Snippet: m.Snippet}
		hit.File, hit.Line = locate(files, m.Line)
		return []Hit{hit}, err
	})
	return hits, errors.Join(err, readErr)
}

func findScratch(stores []Scratch, terms []string) ([]Hit, error) {
	var sessions []Scratch // one per session, with Dir as its files/ folder
	var problems []error
	for _, store := range stores {
		names, err := folders(store.Dir)
		problems = append(problems, err)
		for _, name := range names {
			sessions = append(sessions, Scratch{Project: store.Project, Dir: filepath.Join(store.Dir, name, "files")})
		}
	}
	hits, err := searchAll(sessions, func(session Scratch) ([]Hit, error) {
		files, err := readTexts(session.Dir)
		var hits []Hit
		for _, f := range files {
			name := strings.TrimPrefix(f.path, session.Dir+string(filepath.Separator))
			if m, ok := textmatch.Match(textmatch.Doc{Head: name, Text: f.text}, terms); ok {
				hits = append(hits, Hit{Kind: KindScratch, Project: session.Project, Name: name, Path: f.path, File: f.path, Line: m.Line, Snippet: m.Snippet, Score: m.Score})
			}
		}
		return hits, err
	})
	return hits, errors.Join(append(problems, err)...)
}

// searchAll runs search on every item, a few at a time, and joins the hits in
// the order of the items.
func searchAll[T any](items []T, search func(T) ([]Hit, error)) ([]Hit, error) {
	hits, problems := make([][]Hit, len(items)), make([]error, len(items))
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(items)) {
		workers.Go(func() {
			for i := next.Add(1) - 1; i < int64(len(items)); i = next.Add(1) - 1 {
				hits[i], problems[i] = search(items[i])
			}
		})
	}
	workers.Wait()
	return slices.Concat(hits...), errors.Join(problems...)
}
