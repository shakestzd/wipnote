package main

// Text and JSON output for `wipnote pr audit`, and the work item facts the
// pr commands read from the store (feat-a2deb179).

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/gateledger"
)

// prItemFacts is what the store knows about one work item.
type prItemFacts struct {
	Title    string
	Why      string
	DoneWhen string
	LastGate string
}

// prStore answers work item facts. A nil store answers nothing.
type prStore interface {
	Item(id string) prItemFacts
}

func prItemFor(store prStore, id string) prItemFacts {
	if store == nil {
		return prItemFacts{}
	}
	return store.Item(id)
}

// projectPRStore reads facts from the project's store, as `wipnote review`
// does for its header.
type projectPRStore struct{ root string }

func (s projectPRStore) Item(id string) prItemFacts {
	var f prItemFacts
	if node := loadItemNode(s.root, id); node != nil {
		f.Title = node.Title
		f.Why = sectionAfter(node.Content, "Why")
		f.DoneWhen = sectionAfter(node.Content, "Acceptance Criteria")
	}
	if rec, err := gateledger.StoreForProject(s.root).LatestForWorkItem(id); err == nil && rec != nil {
		f.LastGate = fmt.Sprintf("%s at %s", rec.Status, rec.CheckedAt.UTC().Format("2006-01-02 15:04Z"))
	}
	return f
}

// defaultPRStore is the store of the project wipnote runs in, or nil.
func defaultPRStore() prStore {
	// Read-only commands must not make a store in a repo that has none.
	wipnoteDir, err := findExistingWipnoteDir()
	if err != nil {
		return nil
	}
	return projectPRStore{root: filepath.Dir(wipnoteDir)}
}

// writePRAuditJSON prints the audit as one JSON document.
func writePRAuditJSON(w io.Writer, a *prAudit) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(a)
}

// writePRAudit prints the audit as text, section by section.
func writePRAudit(w io.Writer, a *prAudit) {
	fmt.Fprintf(w, "Range: %s..HEAD (base %s, HEAD %s)\n\n", shortSHA(a.MergeBase), a.Base, shortSHA(a.Head))
	fmt.Fprintf(w, "Commits (%d)\n", len(a.Commits))
	for _, c := range a.Commits {
		ids := strings.Join(prCommitItems(c), ", ")
		if ids == "" {
			ids = "no work item"
		}
		if len(c.Also) > 0 {
			ids += "; also references " + strings.Join(c.Also, ", ")
		}
		fmt.Fprintf(w, "  %s  %s\n    [%s]  %d files  +%d -%d\n", c.Short, c.Subject, ids, len(c.Files), c.Added, c.Removed)
	}
	fmt.Fprintf(w, "\nWork items (%d)\n", len(a.Items))
	for _, it := range a.Items {
		fmt.Fprintf(w, "  %s  %s\n    commits: %s\n    files: %s\n", it.ID, it.Title, strings.Join(it.Commits, ", "), strings.Join(it.Files, ", "))
	}
	fmt.Fprintf(w, "\nChanged files (%d)\n", len(a.Files))
	for _, f := range a.Files {
		items := strings.Join(f.Items, ", ")
		if items == "" {
			items = "no work item"
		}
		fmt.Fprintf(w, "  %s  %s\n", f.Path, items)
	}
	fmt.Fprintf(w, "\nReview: %s\n", a.ReviewText)
	fmt.Fprintf(w, "\nProblems (%d)\n", len(a.Problems))
	for _, p := range a.Problems {
		fmt.Fprintf(w, "  - %s\n    fix: %s\n", p.Message, p.Fix)
	}
	fmt.Fprintf(w, "\nVerdict: %s\n", a.Verdict)
}
