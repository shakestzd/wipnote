// Package secretscan holds the one list of credential patterns in wipnote.
// The delegate run store masks matches in free text (Redact). Scratch capture
// refuses to copy a file that holds one (Match). A caller that stops a person
// asks Certain about each match first.
package secretscan

import (
	"regexp"
	"slices"
	"strings"
)

// Mask replaces a matched credential in Redact's output.
const Mask = "***"

// The token formats that mask a match and also make it certain.
const (
	githubToken = `\bgh[pousr]_[A-Za-z0-9]{20,}`
	awsKeyID    = `\bAKIA[0-9A-Z]{16}\b`
)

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
	{regexp.MustCompile(githubToken), Mask},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`), Mask},
	{regexp.MustCompile(awsKeyID), Mask},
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

// knownToken matches the token formats that a provider documents. It is
// stricter than patterns, which also take a placeholder such as sk-your-key.
var knownToken = regexp.MustCompile(strings.Join([]string{
	githubToken,
	`\bgithub_pat_[A-Za-z0-9]{20,}`,
	awsKeyID,
	`\bASIA[0-9A-Z]{16}\b`,
	`\bsk-(?:ant|proj|svcacct|admin|or)-[A-Za-z0-9_-]{20,}`, // Anthropic, OpenAI, OpenRouter
	`\bsk-[A-Za-z0-9]{32,}`,
	`\bxox[abprs]-[0-9]+-[A-Za-z0-9-]{10,}`, // Slack
	`\b[sr]k_live_[A-Za-z0-9]{20,}`,         // Stripe
	`\bAIza[A-Za-z0-9_-]{35}`,               // Google
	`\bglpat-[A-Za-z0-9_-]{20,}`,            // GitLab
	`\bnpm_[A-Za-z0-9]{36}`,
}, "|"))

// privateKey matches the header of a private key up to the first long run of
// its body. Between them can be PEM headers, and the quotes, escapes and
// indents of a key inside code or JSON.
var privateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----` +
	"(?:\\s|\\\\[nrt]|[\"'`+,|>]|[A-Za-z-]+: [^\\n\\\\]*)*[A-Za-z0-9+/=]{40,}")

// Certain reports whether value, the text of a match, is a credential and not
// only a text that looks like one: it holds a token in a format that a
// provider documents, or a private key with a body.
func Certain(value string) bool { return knownToken.MatchString(value) || PrivateKey(value) != "" }

// PrivateKey returns the start of the first private key with a body in s, or
// "". The header alone is no key. Redact, Match and Spans do not look for one.
func PrivateKey(s string) string { return privateKey.FindString(s) }

// JoinKeys returns lines with each private key on the line where it starts, so
// that a caller who judges line by line sees it whole. The other lines of the
// key are empty, and every line keeps its place.
func JoinKeys(lines []string) []string {
	text := strings.Join(lines, "\n")
	found := privateKey.FindAllStringIndex(text, -1)
	if found == nil {
		return lines
	}
	out := slices.Clone(lines)
	for _, at := range found {
		first := strings.Count(text[:at[0]], "\n")
		last := first + strings.Count(text[at[0]:at[1]], "\n")
		out[first] = strings.Join(lines[first:last+1], "\n")
		clear(out[first+1 : last+1])
	}
	return out
}
