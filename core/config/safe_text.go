package config

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// lens decides on free text. It knows the folders that the text may name.
type lens struct {
	marks   []pathMark       // replaced, and put back by a rollback
	private []*regexp.Regexp // folders that may not be named at all, in any case
	user    *regexp.Regexp   // the user name as a whole word, or nil
	free    int              // how many ../ stay inside the files wipnote knows
}

type pathMark struct{ path, mark string }

// Account names that many machines share. They identify nobody, and words
// such as "root" and "user" are common in instructions.
var sharedNames = regexp.MustCompile(`(?i)^(?:root|user|admin|ubuntu|runner|node|vscode|codespace|docker|dev|app|claude|codex|home)$`)

// forFile is the lens for one file. A relative path may climb to the project
// from a text file inside it. From a user file it may not reach the home
// folder, whose other folders can be projects. The words in a JSON file are
// relative to an unknown folder.
func (l lens) forFile(src source) lens {
	switch depth := strings.Count(src.path, "/"); {
	case src.json():
		l.free = 0
	case src.scope == projectScope:
		l.free = depth
	default:
		l.free = max(depth-1, 0)
	}
	return l
}

// newLens makes the lens for user files, or for the files of project. User
// files are saved from every project, so a project path in them is private.
func newLens(home, project folder, forProject bool) lens {
	var l lens
	// A folder with a mark is private too: a spelling that the mark did not
	// replace could not come back as it was.
	private := []string{home.given, home.real, project.given, project.real}
	if forProject {
		l.marks = append(l.marks, pathMark{project.given, projectMark})
	} else if project.given != "" {
		private = append(private, replacePath(project.given, home.given, homeMark))
	}
	l.marks = append(l.marks, pathMark{home.given, homeMark})
	for _, path := range private {
		if path != "" && path != string(filepath.Separator) {
			l.private = append(l.private, regexp.MustCompile("(?i)"+regexp.QuoteMeta(path)+pathEnd))
		}
	}
	if name := filepath.Base(home.given); !sharedNames.MatchString(name) && len(name) > 1 {
		l.user = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9]|%[0-9A-F]{2})` + regexp.QuoteMeta(name) + `(?:[^A-Za-z0-9]|$)`)
	}
	return l
}

// text cuts URLs, replaces the known folders, and reports what makes the rest
// unsafe, or "".
func (l lens) text(s string) (string, string) {
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return "", "is not text"
	}
	// URLs first: a mark would end the URL, and the rest of a query would stay.
	// Again until nothing changes, because a mark can split two joined URLs.
	for before := ""; s != before; {
		before = s
		s = urlPattern.ReplaceAllStringFunc(s, cutURL)
		for _, m := range l.marks {
			s = replacePath(s, m.path, m.mark)
		}
	}
	return s, l.unsafe(s)
}

func (l lens) unsafe(s string) string {
	switch {
	case secretscan.Match([]byte(s)):
		return "looks like a credential"
	case l.privatePath(s) || l.privatePath(slashes.ReplaceAllString(s, "/")):
		return "names a private path"
	case l.user != nil && l.user.MatchString(s):
		return "holds the user name"
	}
	return ""
}

// name reports a key name that may be shown as it is.
func (l lens) name(key string) bool {
	out, _ := l.text(key)
	return out == key && l.passes(safeName, key)
}

// document is a whole text file. Hiding a part of it would make a version
// that nobody can restore, so a finding refuses the file.
func (l lens) document(data []byte) ([]byte, error) {
	s, why := l.text(string(data))
	switch {
	case why == "is not text":
		return nil, errors.New(why)
	case isJSON(s):
		return nil, errors.New("holds JSON, whose values cannot be checked in a text file")
	}
	check := l.unsafe
	if why == "" {
		check = settingsInText
		why = check(s)
	}
	if why == "" {
		return []byte(s), nil
	}
	return nil, unsafeLine{lineOf(s, func(part string) bool { return check(part) != "" }), why}
}

// isJSON reports text that is nothing but JSON objects and arrays.
func isJSON(s string) bool {
	dec := json.NewDecoder(strings.NewReader(strings.TrimPrefix(s, "\ufeff")))
	for count := 0; ; count++ {
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err == io.EOF && count > 0
		}
		if value[0] != '{' && value[0] != '[' {
			return false
		}
	}
}

const (
	shellGap = `(?:[ \t]|\\\r?\n)+`
	// A value starts with text, or has text for when another variable is not set.
	writtenOut = `(?:["']\s*|\$["'])?[^\s"'$]|["']?(?:[^\s"'$]|[ \t]|\$\w+|\$\{\w+\})*\$\{\w+[^}\w]`
	assignment = `[A-Za-z_]\w*\+?=(?:"[^"\n]*"|'[^'\n]*'|[^\s"'])*`
)

var (
	// A shell command that sets variables, with the options, the names and the
	// other assignments before one whose value is written out. After local only
	// options and assignments count, because the word is common in prose.
	setsVariable = regexp.MustCompile("(?:^|[\\s`;&|(/])(?:(?:export|declare|typeset|readonly|env)(?:" + shellGap + "(?:[-+]\\S*|" + assignment + "|\\w+))*|local(?:" + shellGap + "(?:[-+]\\S*|" + assignment + "))*)" +
		shellGap + "[\"']?[A-Za-z_]\\w*\\+?=(?:" + writtenOut + ")")
	valueObject = regexp.MustCompile(`["'](?:env|headers)["']\s*:\s*\{\s*["']`)
	// Any header of a command that starts with x-, because every service names its
	// login in its own way.
	ownHeader = regexp.MustCompile(`(?i)(?:^|[\s"'(])(?:-H|--header)[\s=]*\\?["']?x-[\w-]+\s*[:=]`)
	headerKey = regexp.MustCompile(`^\s*["']?(?:hooks|env|headers|mcpServers)["']?\s*:`)
)

// settingsInText finds what a settings file would hide: the value that a
// shell command gives a variable or a header, an env or headers object in an
// example, and the hooks and servers that the header of a skill or an agent
// declares.
func settingsInText(s string) string {
	if setsVariable.MatchString(s) || ownHeader.MatchString(s) || valueObject.MatchString(s) {
		return "holds env or header values"
	}
	if lines := strings.Split(strings.TrimPrefix(s, "\ufeff"), "\n"); strings.TrimSpace(lines[0]) == "---" {
		for _, line := range lines[1:] {
			if strings.TrimSpace(line) == "---" {
				break
			}
			if headerKey.MatchString(line) {
				return "declares hooks, servers or env values"
			}
		}
	}
	return ""
}

// lineOf finds the first line that makes found true for the text up to it,
// or 0 when nothing does.
func lineOf(s string, found func(string) bool) int {
	if !found(s) {
		return 0
	}
	lines := strings.SplitAfter(s, "\n")
	ends := make([]int, len(lines))
	for i, end := 0, 0; i < len(lines); i++ {
		end += len(lines[i])
		ends[i] = end
	}
	return 1 + sort.Search(len(lines)-1, func(i int) bool { return found(s[:ends[i]]) })
}

// expand puts the real folders back.
func (l lens) expand(s string) string {
	for _, m := range l.marks {
		s = strings.ReplaceAll(s, m.mark, m.path)
	}
	return s
}
