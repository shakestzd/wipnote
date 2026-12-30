package config

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/hostpath"
)

var (
	// A home folder path outside the dot folders can be another project.
	homeFolder = regexp.MustCompile("(?:~|\\$HOME|\\$\\{HOME\\}|(?i:%(?:USERPROFILE|HOMEPATH)%|\\$env:(?:USERPROFILE|HOME))|" + homeMark + ")[\"']?/[\"']?(?:[^.\\s*\"'`)/<]|\\.\\.)")
	otherHome  = regexp.MustCompile("(?:^|[\\s\"'`(=:])~[A-Za-z][\\w.-]*/")
	// The harness names its folders after a path: -Users-name-project.
	encodedPath = regexp.MustCompile("(?i)(?:^|[/\\s\"'`(=])-(?:Users|home|workspaces|root|Volumes|mnt|media|private)-[A-Za-z0-9]")
	// Folders that hold a person's files. A short name such as media also
	// occurs inside a relative path, so there it must start the path. So must a
	// name in another case, and /users/:id is a route.
	personalFolder = regexp.MustCompile(`/(?:Users|Volumes)/[^\s/]|(?:^|[^\w.}*-]|(?:^|\s)-[A-Za-z])/(?:home|workspaces|mnt|media|private)/[^\s/]|(?i:(?:^|[^\w.}*-]|(?:^|\s)-[a-z])/(?:users|volumes|home|workspaces|mnt|media|private)/\w)|(?i:[a-z]:/(?:users|documents and settings)/)`)

	climbing  = regexp.MustCompile("[^\\s\"'`()<>=:,;|]*\\.\\./[^\\s\"'`()<>=:,;|]*")
	climbsOut = regexp.MustCompile(markStart + "(?:home|project)>[^\\s\"'`]*/\\.\\.(?:/|$)")
	inProject = regexp.MustCompile(projectMark + `[\w./-]*`)
	slashes   = regexp.MustCompile(`(?i)\\+|%2f|~1`)
)

func (l lens) privatePath(s string) bool {
	if climbsOut.MatchString(s) {
		return true
	}
	s = inProject.ReplaceAllString(s, ".")
	if hostpath.Check("text", s) != nil {
		return true
	}
	for _, pattern := range []*regexp.Regexp{personalFolder, homeFolder, otherHome, encodedPath} {
		if pattern.MatchString(s) {
			return true
		}
	}
	for _, path := range climbing.FindAllString(s, -1) {
		if climbs(path) > l.free {
			return true
		}
	}
	return slices.ContainsFunc(l.private, func(path *regexp.Regexp) bool { return path.MatchString(s) })
}

// climbs counts how far above its start a relative path names something.
func climbs(path string) int {
	depth, highest := 0, 0
	for part := range strings.SplitSeq(path, "/") {
		switch {
		case part == "", part == ".":
		case strings.HasSuffix(part, ".."): // also @.. and -I..
			depth--
		case part[0] == '.', part[0] == '*': // a dot folder or a pattern names no project
			depth++
		default:
			highest = max(highest, -depth)
			depth++
		}
	}
	return highest
}

// pathEnd follows the whole name of a folder, not the start of a longer one.
// A period there ends a sentence.
const pathEnd = `(?:\.?(?:[^\w.-]|$))`

var atPathEnd = regexp.MustCompile(`^` + pathEnd)

// replacePath replaces path where it is the whole name of a folder.
func replacePath(s, path, mark string) string {
	if path == "" || path == string(filepath.Separator) {
		return s
	}
	var out strings.Builder
	for {
		i := strings.Index(s, path)
		if i < 0 {
			return out.String() + s
		}
		out.WriteString(s[:i])
		s = s[i+len(path):]
		if atPathEnd.MatchString(s) {
			out.WriteString(mark)
		} else {
			out.WriteString(path)
		}
	}
}
