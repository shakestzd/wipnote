package session

import (
	"regexp"
	"strings"

	"github.com/shakestzd/wipnote/core/slug"
)

// Crumb separates a parent label from the worker name in a Claude session
// name (U+203A with a space each side).
const Crumb = " › "

// TitleSep separates the parts of a session name: a worker's title from the
// name its caller gave it. Sessions named by wipnote before titles replaced
// launch names carry "wipnote-20261116-22.59.16 · fix stop drafts".
const TitleSep = " · "

// maxCrumbName bounds a plain parent name used as a label.
const maxCrumbName = 24

// oldCodes is what earlier versions put before a title: a work item id, or a
// launch name ending in its date and time.
var oldCodes = regexp.MustCompile(`^(?:(?:feat|bug|spk|chr|trk|plan)-[0-9a-f]{8} |[a-z0-9-]*\d{8}-\d{2}\.\d{2}\.\d{2} · )`)

// oldLaunch is an earlier version's launch name for an item:
// "<item-id>-<slug of title>".
var oldLaunch = regexp.MustCompile(`^(?:feat|bug|spk|chr|trk|plan)-[0-9a-f]{8}-([a-z0-9-]+)$`)

// ParentLabel is the label a worker's Claude session name starts with, from
// the caller's current session name (empty when unreadable) and its session
// id: a name that already holds a breadcrumb stays whole so nested chains
// grow; the codes an earlier version put before a title are dropped; any other
// name is cut to 24 runes, at a space when there is one; with no name, the
// session id's first 8 characters.
// With no caller at all the label is empty.
func ParentLabel(callerName, callerSession string) string {
	name := strings.TrimSpace(callerName)
	switch {
	case strings.Contains(name, Crumb):
		return name
	case name != "":
		if m := oldLaunch.FindStringSubmatch(name); m != nil {
			name = strings.ReplaceAll(m[1], "-", " ")
		}
		if title := strings.TrimSpace(oldCodes.ReplaceAllString(name, "")); title != "" {
			name = title
		}
		return cutCrumb(name)
	case callerSession == "":
		return ""
	case len(callerSession) > 8:
		return callerSession[:8]
	}
	return callerSession
}

// cutCrumb cuts name to maxCrumbName runes, at the last space when the cut
// falls inside a word.
func cutCrumb(name string) string {
	r := []rune(name)
	if len(r) <= maxCrumbName {
		return name
	}
	cut := string(r[:maxCrumbName])
	if i := strings.LastIndex(cut, " "); i > 0 && r[maxCrumbName] != ' ' {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}

// WorkerTitle is what a person sees a worker called: its work item's title. A
// name the caller chose follows the title, because several workers can share
// one item. With no title it is the name alone.
func WorkerTitle(name, workItem, workTitle string) string {
	if strings.TrimSpace(workTitle) == "" {
		return name
	}
	title := slug.WorkTitle(workItem, workTitle, slug.TitleWidth)
	if name == "" || name == slug.WorkerName(workItem, workTitle) {
		return title
	}
	return title + TitleSep + name
}

// ClaudeSessionName is the --name of a new Claude worker: the parent label,
// Crumb, then the worker's title; the bare title with no label.
func ClaudeSessionName(label, title string) string {
	if label == "" {
		return title
	}
	return label + Crumb + title
}
