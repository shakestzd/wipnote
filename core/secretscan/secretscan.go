// Package secretscan holds the one list of credential patterns in wipnote.
// The delegate run store masks matches in free text (Redact). Scratch capture,
// notes and the config history refuse text that holds one (Match).
package secretscan

import "regexp"

// Mask replaces a matched credential in Redact's output.
const Mask = "***"

// keyName is a name that stands for a credential, also as the last word of a
// longer name such as DB_PASSWORD or accessToken.
const keyName = `(?:(?i:(?:\b|_)(?:(?:api[_-]?)?key|token|secret|passw(?:or)?d|passphrase|pwd|credentials?|auth(?:orization)?))|[a-z0-9](?:Key|Token|Secret|Password))`

// argument is one word of a command line, with or without quotes.
const argument = `(?:"[^"]*"|'[^']*'|[^\s"']+)`

// patterns find credentials in free text. They run on Go's RE2 engine, which
// is linear in the input: orch's backtracking regexes took seconds on 8000
// characters (orch-inventory section 7, issue R).
var patterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	// A whole private key, or its start when the end is missing.
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z)`), Mask},
	// Before key: value, which would take the word Bearer for the value.
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "${1} " + Mask},
	// key=value, key: value and "key": "value". Each way to quote the value has
	// its own branch, because a quoted value can hold spaces.
	{regexp.MustCompile(`(` + keyName + `)(?:(\\"\s*[:=]\s*\\")(?:[^"\\\n]|\\[^"])+` +
		`|(["']?\s*[:=]\s*")(?:[^"\\\n]|\\.)+` +
		`|(["']?\s*[:=]\s*')[^'\n]+` +
		`|(["']?\s*[:=]\s*)[^\s"',;&\\]+)`), "${1}${2}${3}${4}${5}" + Mask},
	{regexp.MustCompile(`(\b[A-Z0-9_]*(?:SECRET|TOKEN|PASSWORD|PASSWD|API_?KEY|CREDENTIAL)S?_[A-Z0-9_]+=["']?)[^\s"'$]+`), "${1}" + Mask},
	{regexp.MustCompile(`(?i)(secret_access_key\s+)[^\s=:]+`), "${1}" + Mask},
	// --token value, -u user:password and //user:password@host
	{regexp.MustCompile(`(?i)((?:^|[\s"'(=])--?(?:[a-z0-9]+[_-])*(?:api[_-]?key|key|token|secret|passw(?:or)?d|passphrase|pwd|credentials?|auth|bearer|pat)[\s=]+)` + argument), "${1}" + Mask},
	{regexp.MustCompile(`((?:^|[\s"'(])(?:-u|--user|--proxy-user)[\s=]*["']?[^\s"':]+:)[^\s"']+`), "${1}" + Mask},
	{regexp.MustCompile(`(//[^/\s:@]*:)[^/\s@]+@`), "${1}" + Mask + "@"},
	// Cookies, other headers that carry a login, and -p of database clients.
	{regexp.MustCompile(`(\bcurl\s(?:(?:[^\n]|\\\n)*\s)?(?:-b\s*|-[A-Za-z]+b\s+|--cookie[\s=]+))` + argument), "${1}" + Mask},
	{regexp.MustCompile(`(?i)(\b(?:set-)?cookie:\s*)[^\s=;]+=[^\s"']+`), "${1}" + Mask},
	{regexp.MustCompile(`((?:^|[\s"'(])(?:-H|--header)[\s=]*["']?(?i:x-[\w-]+|cookie|[\w-]*(?:auth|key|token|secret)[\w-]*)["']?\s*[:=]\s*)[^"'\n]+`), "${1}" + Mask},
	{regexp.MustCompile(`(\b(?:(?:mysql\w*|mariadb)\s(?:[^\n]*\s)?-p|sshpass\s+-p\s*))` + argument), "${1}" + Mask},
	{regexp.MustCompile(`(?i)(hooks\.slack\.com/services/|discord(?:app)?\.com/api/webhooks/)[^\s"']+`), "${1}" + Mask},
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
