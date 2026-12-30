// Package secretscan holds the one list of credential patterns in wipnote.
// The delegate run store masks matches in free text (Redact). Scratch capture
// refuses to copy a file that holds one (Match).
package secretscan

import (
	"regexp"
	"slices"
	"strings"
)

// Mask replaces a matched credential in Redact's output.
const Mask = "***"

// patterns find credentials in free text. They run on Go's RE2 engine, which
// is linear in the input: orch's backtracking regexes took seconds on 8000
// characters (orch-inventory section 7, issue R).
var patterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	// A whole authorization header, before key: value takes its scheme for the value.
	{regexp.MustCompile(`(?i)\b(authorization\\?["']?\s*[:=]\s*\\?["']?)(?:bearer|basic)\s+[^\s"',;&\\]+`), "${1}" + Mask},
	// key=value, key: value and "key": "value" for secret-sounding keys
	{regexp.MustCompile(`(?i)\b((?:api[_-]?)?key|token|secret|passw(?:or)?d|pwd|credentials?|auth(?:orization)?)("?\s*[:=]\s*"?)[^\s"',;&]+`), "${1}${2}" + Mask},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "${1} " + Mask},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}`), Mask},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}`), Mask},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`), Mask},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), Mask},
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), Mask},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}`), Mask},
}

// Redact masks credentials in s. It is linear in len(s).
func Redact(s string) string {
	for _, p := range patterns {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return s
}

// Match reports whether b holds text that any pattern matches. It is linear
// in len(b) and never changes b.
func Match(b []byte) bool {
	for _, p := range patterns {
		if p.re.Match(b) {
			return true
		}
	}
	return false
}

// Spans returns the start and the end of each credential that the patterns
// match in s, in order. What Redact keeps in front of one is not part of it.
func Spans(s string) [][2]int {
	var all [][2]int
	for _, p := range patterns {
		for _, m := range p.re.FindAllStringSubmatchIndex(s, -1) {
			start, end := slices.Max(append(m[2:len(m):len(m)], m[0])), m[1] // the groups are what is kept
			start = end - len(strings.TrimLeft(s[start:end], " \t\r\n"))
			all = append(all, [2]int{start, end})
		}
	}
	slices.SortFunc(all, func(a, b [2]int) int { return a[0] - b[0] })
	var out [][2]int
	for _, span := range all {
		if last := len(out) - 1; last >= 0 && span[0] < out[last][1] { // two patterns, one credential
			out[last][1] = max(out[last][1], span[1])
		} else {
			out = append(out, span)
		}
	}
	return out
}
