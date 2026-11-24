package main

// The plan `wipnote pr tidy` follows (feat-a2deb179): one group per work
// item, placed where its first commit was. A fixup!, squash! or amend!
// commit joins the group of the commit it targets. A commit that names no
// item, or several, is its own group and stays as it is.

import (
	"fmt"
	"io"
	"regexp"
	"strings"
)

// prPlanGroup is one commit of the rewritten branch.
type prPlanGroup struct {
	ID      string     // "" for a commit kept as it is
	Commits []prCommit // original commits, oldest first
}

// planPRTidy groups the range's commits. A fixup joins the group of its
// target, even a target that names no work item.
func planPRTidy(commits []prCommit) []prPlanGroup {
	var groups []prPlanGroup
	byID := map[string]int{}
	groupOf := map[string]int{}
	for _, c := range commits {
		gi, ok := -1, false
		if c.FixupOf != "" {
			gi, ok = groupOf[c.FixupOf]
		}
		if !ok && c.Owner != "" {
			gi, ok = byID[c.Owner]
		}
		if !ok {
			gi = len(groups)
			groups = append(groups, prPlanGroup{ID: c.Owner})
			if c.Owner != "" {
				byID[c.Owner] = gi
			}
		}
		groups[gi].Commits = append(groups[gi].Commits, c)
		groupOf[c.SHA] = gi
	}
	return groups
}

// prPlanChanges reports whether the plan rewrites anything.
func prPlanChanges(groups []prPlanGroup) bool {
	for _, g := range groups {
		if len(g.Commits) > 1 {
			return true
		}
	}
	return false
}

// writePRTidyPlan prints old commits to new commits.
func writePRTidyPlan(w io.Writer, groups []prPlanGroup) {
	n := 0
	for _, g := range groups {
		n += len(g.Commits)
	}
	fmt.Fprintf(w, "Plan: %d commits become %d\n", n, len(groups))
	for i, g := range groups {
		label := g.ID
		if label == "" {
			label = "kept as is"
		}
		fmt.Fprintf(w, "  %d. %s\n", i+1, label)
		for _, c := range g.Commits {
			fmt.Fprintf(w, "       %s %s\n", c.Short, c.Subject)
		}
	}
}

var prTrailerLineRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*):\s+\S`)

// prSplitMessage splits a message into subject, body and the trailer lines
// of its last paragraph.
func prSplitMessage(msg string) (subject, body string, trailers []string) {
	msg = strings.ReplaceAll(msg, "\r\n", "\n") // a CRLF message has paragraphs too
	subject, rest, _ := strings.Cut(strings.TrimSpace(msg), "\n")
	paras := strings.Split(strings.TrimSpace(rest), "\n\n")
	if len(paras) > 0 && paras[0] == "" {
		paras = nil
	}
	// Trailers can sit in more than one closing paragraph (a Refs line, a
	// blank line, then Co-Authored-By), so take every closing trailer paragraph.
	for n := len(paras); n > 0; n = len(paras) {
		lines := strings.Split(strings.TrimSpace(paras[n-1]), "\n")
		if !prAllTrailers(lines) {
			break
		}
		trailers = append(lines, trailers...)
		paras = paras[:n-1]
	}
	return subject, strings.TrimSpace(strings.Join(paras, "\n\n")), trailers
}

func prAllTrailers(lines []string) bool {
	for _, l := range lines {
		if !prTrailerLineRe.MatchString(strings.TrimSpace(l)) {
			return false
		}
	}
	return true
}

// prForeignRefs is a Refs: or Fixes: trailer without the work item ids the
// group's own Refs trailer already carries, or "" when nothing else is left.
// An issue number or a track id stays.
func prForeignRefs(line string) string {
	key, val, _ := strings.Cut(strings.TrimSpace(line), ":")
	var kept []string
	dropped := false
	for _, tok := range strings.Split(val, ",") {
		if tok = strings.TrimSpace(tok); prCodeItemRe.MatchString(tok) {
			dropped = true
		} else if tok != "" {
			kept = append(kept, tok)
		}
	}
	switch {
	case len(kept) == 0:
		return ""
	case !dropped:
		return strings.TrimSpace(line)
	}
	return key + ": " + strings.Join(kept, ", ")
}

func prTrailerKey(line string) string {
	key, _, _ := strings.Cut(strings.TrimSpace(line), ":")
	return strings.ToLower(key)
}

// prGroupMessage is the message of a group commit: the first commit's
// message, the other commits' subjects as bullets, then one Refs trailer and
// every distinct Co-Authored-By and Claude-Session trailer. The Refs trailer
// names the owner, then any spike the commits also reference.
func prGroupMessage(g prPlanGroup) string {
	subject, body, firstTrailers := prSplitMessage(g.Commits[0].Message)
	refs := []string{g.ID}
	for _, c := range g.Commits {
		for _, id := range c.Also {
			refs = appendUnique(refs, id)
		}
	}
	var trailers []string
	if g.ID != "" { // a group kept for its fixups names no work item
		trailers = append(trailers, "Refs: "+strings.Join(refs, ", "))
	}
	for _, t := range firstTrailers {
		switch prTrailerKey(t) {
		case "co-authored-by", "claude-session":
		case "refs", "fixes":
			if kept := prForeignRefs(t); kept != "" {
				trailers = appendUnique(trailers, kept)
			}
		default:
			trailers = appendUnique(trailers, strings.TrimSpace(t))
		}
	}
	var bullets []string
	for i, c := range g.Commits {
		if _, isFixup := prFixupTarget(c.Subject); i > 0 && !isFixup && !prIsWIP(c.Subject) {
			bullets = append(bullets, "- "+c.Subject)
		}
		_, _, tr := prSplitMessage(c.Message)
		for _, t := range tr {
			if k := prTrailerKey(t); k == "co-authored-by" || k == "claude-session" {
				trailers = appendUnique(trailers, strings.TrimSpace(t))
			}
		}
	}
	parts := []string{subject}
	if body != "" {
		parts = append(parts, body)
	}
	if len(bullets) > 0 {
		parts = append(parts, strings.Join(bullets, "\n"))
	}
	if len(trailers) > 0 {
		parts = append(parts, strings.Join(trailers, "\n"))
	}
	return strings.Join(parts, "\n\n") + "\n"
}
