package sessionalias

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/slug"
)

const (
	minSuffix    = 4
	maxSuffix    = 32 // a whole UUID without its hyphens
	slugRunes    = 30 // the launcher's cut of the project name
	maxRoleRunes = 16
	minBaseRunes = 8
)

// launchStamp is the timestamp the launcher ends its default name with.
var launchStamp = regexp.MustCompile(`^\d{8}-\d{2}\.\d{2}\.\d{2}$`)

// IsLaunchDefault reports whether title is the name the launcher makes up for
// the project in projectDir: <project-slug>-<timestamp>, or the bare
// timestamp it uses with no project.
func IsLaunchDefault(title, projectDir string) bool {
	title = strings.TrimSpace(title)
	if project := slug.Make(filepath.Base(projectDir), slugRunes); project != "" {
		title = strings.TrimPrefix(title, project+"-")
	}
	return launchStamp.MatchString(title)
}

// CleanTopic is a transcript title or prompt as usable alias context. It is ""
// for a launch default and for a name this package made for sessionID, which
// would otherwise gain a second suffix each time it came back.
func CleanTopic(title, sessionID, projectDir string) string {
	title = oneLine(title)
	if head, rest, ok := strings.Cut(title, slug.TitleSep); ok && IsLaunchDefault(head, projectDir) {
		title = rest
	}
	last := title[strings.LastIndex(title, " ")+1:]
	if IsLaunchDefault(title, projectDir) || slices.Contains(suffixes(sessionID), last) {
		return ""
	}
	return title
}

// Name is the alias for a session: the work title, or the first prompt topic,
// cut at a word boundary, then the worker role, then a short session id suffix
// that grows while taken reports the name as another session's. It is "" with
// neither title nor topic.
func Name(title, topic, role, sessionID string, taken func(string) bool) string {
	names := candidates(title, topic, role, sessionID)
	for _, n := range names {
		if taken == nil || !taken(n) {
			return n
		}
	}
	return ""
}

// candidates is every name the inputs allow, shortest suffix first.
func candidates(title, topic, role, sessionID string) []string {
	base := oneLine(title)
	if base == "" {
		base = oneLine(topic)
	}
	if base == "" {
		return nil
	}
	var out []string
	for _, suffix := range suffixes(sessionID) {
		out = append(out, compose(base, oneLine(role), suffix))
	}
	return out
}

// suffixes is every id suffix a name of sessionID may end with, shortest first.
func suffixes(sessionID string) []string {
	id := []rune(compactID(sessionID))
	if len(id) == 0 {
		return nil
	}
	var out []string
	longest := min(len(id), maxSuffix)
	for n := min(minSuffix, longest); ; n = min(n+2, longest) {
		out = append(out, string(id[:n]))
		if n == longest {
			return out
		}
	}
}

func compose(base, role, suffix string) string {
	room := max(0, MaxAliasRunes-utf8.RuneCountInString(suffix)-1)
	tail := " " + suffix
	if role != "" {
		role = slug.CutWords(role, maxRoleRunes)
		if left := room - utf8.RuneCountInString(slug.TitleSep+role); left >= minBaseRunes {
			room, tail = left, slug.TitleSep+role+tail
		}
	}
	return slug.CutWords(base, room) + tail
}

// oneLine drops control characters and collapses whitespace.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if breaksLine(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.Join(strings.Fields(s), " ")
}

func compactID(sessionID string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, sessionID)
}
