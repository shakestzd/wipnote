package hooks

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// checkSpecDispatchGuard returns an advisory when the root session dispatches
// a coder for a feature or bug that has no Acceptance Criteria, so a worker is
// not sent off without a done-when. It checks the first item each coder request
// names, since later ids are usually cited for context. "" means no opinion.
func checkSpecDispatchGuard(event *CloudEvent, ctx *toolUseContext) string {
	if ctx == nil || ctx.ProjectDir == "" || ctx.IsSubagent || os.Getenv(DelegateRunEnv) != "" {
		return ""
	}
	seen := map[string]bool{}
	var msgs []string
	for _, req := range implementerDispatches(event) {
		ids := dispatchWorkItems([]map[string]any{req}, ctx)
		if len(ids) == 0 || seen[ids[0]] {
			continue
		}
		id := ids[0]
		seen[id] = true
		if !lacksCriteria(ctx.ProjectDir, id) {
			continue
		}
		msgs = append(msgs, fmt.Sprintf("wipnote spec advisory: %s has no Acceptance Criteria. "+
			"Write its done-when and files before you dispatch a coder "+
			"(wipnote %s set-description %s).", id, itemKind(id), id))
	}
	return strings.Join(msgs, "\n")
}

// lacksCriteria reports whether the item exists and states no criteria, either
// under a heading in its description or in a spec section. An item that cannot
// be read gets no opinion.
func lacksCriteria(projectDir, id string) bool {
	node := canonicalWorkItemNode(projectDir, id)
	if node == nil || contentSection(node.Content, "acceptance criteria", "done when", "done-when") != "" {
		return false
	}
	for _, sub := range []string{"features", "bugs"} {
		data, err := os.ReadFile(filepath.Join(projectDir, ".wipnote", sub, id+".html"))
		if err == nil && specStatesCriteria(string(data)) {
			return false
		}
	}
	return true
}

var (
	htmlTagPattern = regexp.MustCompile(`<[^>]*>`)
	// checkboxPrefixPattern is the "1. [ ]" ahead of a criterion's text.
	checkboxPrefixPattern = regexp.MustCompile(`^[\s\-\d.]*\[[ xXfF]?\]`)
	htmlCommentPattern    = regexp.MustCompile(`(?s)<!--.*?-->`)
	// placeholderPattern is what a spec-template.md line leaves once its
	// comment is gone.
	placeholderPattern = regexp.MustCompile(`^-\s*\*\*(WHEN|THEN)\*\*$`)
)

// criteriaTitles are the "## " parts of a spec that state criteria.
var criteriaTitles = []string{"acceptance criteria", "done when", "done-when",
	"added requirements", "modified requirements"}

// specStatesCriteria reports whether the spec section of page has text in a
// part that states criteria. A problem statement or a file list is not enough.
func specStatesCriteria(page string) bool {
	_, rest, found := strings.Cut(page, `<section class="spec">`)
	if !found {
		return false
	}
	body, _, _ := strings.Cut(rest, "</section>")
	text := html.UnescapeString(htmlTagPattern.ReplaceAllString(body, "\n"))
	text = htmlCommentPattern.ReplaceAllString(text, "")
	in := false
	for line := range strings.SplitSeq(text, "\n") {
		t := strings.TrimSpace(line)
		if title, ok := strings.CutPrefix(t, "## "); ok {
			title = strings.ToLower(title)
			in = slices.ContainsFunc(criteriaTitles, func(c string) bool { return strings.HasPrefix(title, c) })
			continue
		}
		if !in || strings.HasPrefix(t, "#") || placeholderPattern.MatchString(t) {
			continue
		}
		if strings.TrimSpace(checkboxPrefixPattern.ReplaceAllString(t, "")) != "" {
			return true
		}
	}
	return false
}

func itemKind(id string) string {
	if strings.HasPrefix(id, "bug-") {
		return "bug"
	}
	return "feature"
}
