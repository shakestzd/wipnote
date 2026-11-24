package main

// `wipnote pr body` prints the facts an agent needs to write a pull request
// description, then the repo's template (feat-a2deb179). It states no claim
// of its own: every line comes from git or from the store.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// prTemplatePaths are the single-file template locations, in order.
var prTemplatePaths = []string{
	".github/pull_request_template.md",
	".github/PULL_REQUEST_TEMPLATE.md",
	"pull_request_template.md",
	"PULL_REQUEST_TEMPLATE.md",
	"docs/pull_request_template.md",
	"docs/PULL_REQUEST_TEMPLATE.md",
}

// prTemplateDir holds several templates. The first file is used.
const prTemplateDir = ".github/PULL_REQUEST_TEMPLATE"

// prDefaultOutline is printed when the repo has no template.
var prDefaultOutline = []string{"Summary", "Changes by work item", "How it was checked", "Review", "Not checked"}

// writePRBody prints the body facts for merge-base(base, HEAD)..HEAD in dir.
func writePRBody(w io.Writer, dir, base string, store prStore) error {
	a, err := buildPRAudit(dir, base, store)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "# Pull request facts\n\nRange: `%s..%s` against `%s`: %d commits, %d work items.\n",
		shortSHA(a.MergeBase), shortSHA(a.Head), a.Base, len(a.Commits), len(a.Items))
	fmt.Fprintf(w, "\n## Work items\n")
	if len(a.Items) == 0 {
		fmt.Fprintf(w, "\nNone.\n")
	}
	for _, it := range a.Items {
		writePRBodyItem(w, it, prItemFor(store, it.ID), a.Commits)
	}
	fmt.Fprintf(w, "\n## Unattributed commits\n\n")
	n := 0
	for _, c := range a.Commits {
		if len(c.IDs) == 0 && len(c.Parents) < 2 {
			fmt.Fprintf(w, "- `%s` %s\n", c.Short, c.Subject)
			n++
		}
	}
	if n == 0 {
		fmt.Fprintf(w, "None.\n")
	}
	fmt.Fprintf(w, "\n## Review\n\n%s\n", a.ReviewText)
	root, err := prRepoRoot(dir)
	if err != nil {
		return err
	}
	writePRTemplate(w, root)
	return nil
}

// writePRBodyItem prints one work item's facts, commits and files.
func writePRBodyItem(w io.Writer, it prItemRow, f prItemFacts, commits []prCommit) {
	fmt.Fprintf(w, "\n### %s", it.ID)
	if f.Title != "" {
		fmt.Fprintf(w, ": %s", f.Title)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w)
	for _, kv := range [][2]string{{"Why", f.Why}, {"Done when", f.DoneWhen}, {"Last gate", f.LastGate}} {
		if kv[1] != "" {
			fmt.Fprintf(w, "- %s: %s\n", kv[0], kv[1])
		}
	}
	var files []prFileStat
	fileIndex := map[string]int{}
	for _, c := range commits {
		if !slices.Contains(prCommitItems(c), it.ID) {
			continue
		}
		fmt.Fprintf(w, "- Commit `%s` %s\n", c.Short, c.Subject)
		for _, fs := range c.Files {
			i, ok := fileIndex[fs.Path]
			if !ok {
				i = len(files)
				fileIndex[fs.Path] = i
				files = append(files, prFileStat{Path: fs.Path})
			}
			files[i].Added += fs.Added
			files[i].Removed += fs.Removed
		}
	}
	fmt.Fprintln(w, "- Files:")
	for _, fs := range files {
		fmt.Fprintf(w, "  - `%s` +%d -%d\n", fs.Path, fs.Added, fs.Removed)
	}
}

// findPRTemplate returns the repo-relative path and text of the template,
// or "" when the repo has none.
func findPRTemplate(root string) (string, string) {
	for _, rel := range prTemplatePaths {
		if b, err := os.ReadFile(filepath.Join(root, rel)); err == nil {
			return rel, string(b)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, prTemplateDir))
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		// Skip .DS_Store, .gitkeep and anything that is not a Markdown template.
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			continue
		}
		rel := prTemplateDir + "/" + e.Name()
		if b, err := os.ReadFile(filepath.Join(root, rel)); err == nil {
			return rel, string(b)
		}
	}
	return "", ""
}

// writePRTemplate prints the template verbatim, or the default outline.
func writePRTemplate(w io.Writer, root string) {
	rel, text := findPRTemplate(root)
	if rel != "" {
		fmt.Fprintf(w, "\n## Pull request template (`%s`)\n\n%s", rel, text)
		return
	}
	fmt.Fprintf(w, "\n## Description outline\n\nThe repo has no pull request template. Use these headings:\n\n")
	for _, h := range prDefaultOutline {
		fmt.Fprintf(w, "### %s\n\n", h)
	}
}
