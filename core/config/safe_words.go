package config

import (
	"regexp"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// These rules decide on the free text inside a JSON file. Each one lists what
// may pass, so a form that nobody thought of is hidden. The credential list and
// the path checks run on what passes.
const plainWord = `[\w./]+(?:-[\w./]+)*`

var (
	// A model can end in the size of its context, as in opus[1m].
	safeWord = regexp.MustCompile(`^` + plainWord + `(?:\[\d{1,3}[a-z]\])?$`)
	safeName = regexp.MustCompile(`^[\w$@][\w.@/$-]{0,199}$`)
	safeTime = regexp.MustCompile(`^\d{4}-\d\d-\d\d(?:T\d\d:\d\d:\d\d(?:\.\d{1,9})?Z)?$`)
	safeTool = regexp.MustCompile(`^(?:\w|\*)[\w.*-]*$`)
	// Names of tools, each with .* or * in it, between bars.
	safeMatcher = regexp.MustCompile(`^(?:(?:\w|\.?\*)(?:[\w-]|\.?\*)*(?:\||$))*$`)
	safeURL     = regexp.MustCompile(`^https?://\w[\w.-]*(?::\d{1,5})?(?:/[\w./~-]*)?(?:` + urlMark + `)?$`)

	fewWords = regexp.MustCompile(`^(?:` + plainWord + `(?: ` + plainWord + `){0,5})?(?: ?\*|:\*)?$`)
	// Parts between slashes: a name with wildcards, [a set] or {a,list}.
	pathGlob   = regexp.MustCompile(`^(?:@?(?:[\w.*?~!]|\[[\w.]*\]|\{[\w.,*-]*\})(?:[\w.*?-]|\[[\w.]*\]|\{[\w.,*-]*\})*(?:/|$)|/)*$`)
	domainGlob = regexp.MustCompile(`^domain:[\w*][\w.*-]*$`)
	// The id that claude.ai gives a connector takes the place of a server's name. It
	// names the connector and opens nothing.
	connectorID = regexp.MustCompile(`^mcp__[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}(__|$)`)
	pathMarks   = strings.NewReplacer(homeMark, "", projectMark, "")
)

// passes applies one of the patterns above to a value that is shown as it is.
func (l lens) passes(pattern *regexp.Regexp, v string) bool {
	return pattern.MatchString(v) && !looksRandom(v) && l.unsafe(v) == ""
}

func (l lens) link(v string) (string, bool) {
	text, why := l.text(v)
	return text, why == "" && safeURL.MatchString(text) && !looksRandom(strings.TrimSuffix(text, urlMark))
}

// permission shows a rule, or its tool alone when the arguments do not pass.
func (l lens) permission(v string) string {
	rule, err := claudesettings.ParseRule(v)
	if err != nil || !l.passes(safeTool, connectorID.ReplaceAllString(rule.Tool, "mcp__connector$1")) {
		return mark(v)
	}
	if !strings.Contains(v, "(") {
		return rule.Tool
	}
	if shown, ok := l.arguments(rule.Tool, rule.Arguments); ok {
		return rule.Tool + "(" + shown + ")"
	}
	return rule.Tool + "(" + rulesMark + ")"
}

func (l lens) arguments(tool, v string) (string, bool) {
	pattern := fewWords
	switch tool {
	case "Read", "Edit":
		pattern = pathGlob
	case "WebFetch":
		if !strings.HasPrefix(v, "domain:") {
			return l.link(v)
		}
		pattern = domainGlob
	}
	text, why := l.text(v)
	plain := pathMarks.Replace(text)
	return text, why == "" && pattern.MatchString(plain) && !looksRandom(plain)
}

var (
	wordPart = regexp.MustCompile(`[A-Za-z0-9]+`)
	letterOr = regexp.MustCompile(`[A-Z]?[a-z]+|[A-Z]+|[0-9]+`)
)

// looksRandom finds a part that nobody wrote by hand: a long run of letters or
// digits, or many short runs, as in a key or an id. Names such as
// bypassPermissionsMode, python3 and 20250929 do not match.
func looksRandom(s string) bool {
	mixed := 0
	for _, part := range wordPart.FindAllString(s, -1) {
		runs := letterOr.FindAllString(part, -1)
		if len(runs) >= 5 && len(part) < 3*len(runs) {
			return true
		}
		for _, run := range runs {
			if len(run) > 20 || run[0] <= '9' && len(run) > 8 {
				return true
			}
		}
		if strings.ContainsAny(part, "0123456789") && strings.Trim(part, "0123456789") != "" {
			mixed++
			if len(part) >= 16 {
				return true
			}
		}
	}
	return mixed >= 3
}
