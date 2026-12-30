// Package secretscan holds the one list of credential patterns in wipnote.
// The delegate run store masks matches in free text (Redact). Scratch capture,
// notes and config show refuse text that holds one (Match).
package secretscan

import (
	"regexp"
	"slices"
	"strings"
)

// Mask replaces a matched credential in Redact's output.
const Mask = "***"

// keyName ends in a word for a credential, alone or at the end of a longer name
// such as DB_PASSWORD, PGPASSWORD or accessToken. The last
// rule has the longer names that end in key.
const keyName = `(?:(?i:\bkey|(?:\b|_)(?:token|secret|pwd|credentials?|creds|auth(?:orization)?)|password|passwd|passphrase|` + secretKey + `)` +
	`|[a-z0-9](?:Token|Secret)|[A-Z0-9](?:TOKEN|SECRET|_PASS|_PAT))`

const secretKey = `(?:api|access|account|auth|client|encryption|master|private|secret|service|signing|ssh)[_-]?key`

const separator = `\\?["']?\s*\+?[:=]\s*`

// quoted is a string in quotes, which can hold line ends.
const (
	doubleRest = `(?:[^"\\]|\\(?s:.))*"`
	singleRest = `[^']*'`
	quoted     = `(?:"` + doubleRest + `|'` + singleRest + `)`

	valueStart = `[^\s"',;&]`
	// A number alone is a count or a limit, as in TOKEN_COUNT=42.
	noNumber = `(?:[^\s"',;&$\d]|\d+[,;&]*[^\s"',;&\d])`
)

// value is the start of a value whose first character fits start. In quotes it
// can begin with a space, one of ,;& or the other quote too.
func value(start string) string {
	return `(?:\$?"[\s,;&']*` + start + doubleRest + `|\$?'[\s,;&"]*` + start + singleRest + `|(?:\\?(?:"[,;&']*|'[,;&"]*))?` + start + `)`
}

// argument is a value that can begin with one of ,;& without quotes too, as the
// argument of a command.
func argument(start string) string {
	return `(?:[,;&]+` + start + `|` + value(start) + `)`
}

// before is what stands before a flag of interest of a command, over the end of a
// line after a backslash or in quotes. It goes over a quote as a whole last, so
// that the first flag counts, also one in the quote.
func before(command string) string {
	return `\b` + command + `\b(?:\\\r?\n|[^\n]|(?:[=:]|[ \t]--?[\w-]+)[ \t]*` + quoted + `)*?\s`
}

// login is flag and user:password. Both are the value, because services take an API
// key in either place. The quotes can be around both, around each one or absent.
// need is what the name must hold.
func login(flag, need string) string {
	double, single, bare := `(?:[^"\\:\n]|\\.)*`, `[^':\n]*`, `[^\s"':]*`
	return `(` + flag + `)(?:\$?"` + double + need + double + `:[\s,;&']*` + valueStart +
		`|\$?'` + single + need + single + `:[\s,;&"]*` + valueStart +
		`|(?:"` + double + need + double + `"|'` + single + need + single + `'|\\["'][^\n"':]*` + need + bare + `(?:\\["'])?|` + bare + need + bare + `):` + argument(valueStart) + `)`
}

// rules find where a credential starts: a label that stays, which ends with the
// last group that took part, and the start of the value. valueEnd alone decides
// where the value ends. A match without a group is a plain name.
//
// The patterns run on Go's RE2 engine, which is linear in the input: orch's
// backtracking regexes took seconds on 8000 characters (orch-inventory section
// 7, issue R).
var rules = compile(
	// key=value, key: value and "key": "value", an authorization header included.
	`(`+keyName+separator+`)`+value(valueStart),
	// SECRET_VALUE=x
	`(\b[A-Z0-9_]*(?:SECRET|TOKEN|PASSWORD|PASSWD|API_?KEY|CREDENTIAL)S?_[A-Z0-9_]+=)`+argument(noNumber),
	`(?i)(secret_access_key\s+)`+argument(valueStart),
	`(?i)(\b(?:bearer|basic)\s+)\\?["']?[A-Za-z0-9._~+/=-]{8,}`,
	// An API key can be the user name, with an empty password. This stands before the rule
	// for -u, whose match would cut the text after the colon.
	`(`+before("curl")+`(?:-[A-Za-z]*[uU]\s*|--(?:proxy-)?user[\s=]+))(?:"[^":$]+"?|'[^':]+'?|\\?["']?[^\s"':$]+):\\?["']?(?:\s|$)`,
	// --token value and -u user:password. A number before the colon can be an
	// account and its group, as in docker run -u 1000:1000, but never for curl,
	// and names are a group for the commands that start a container,
	// where the user name can also be empty.
	`(?i)((?:^|[\s"'(=])--?(?:[a-z0-9]+[_-])*(?:`+secretKey+`|token|secret|(?:tls)?passw(?:or)?d|passphrase|pwd|credentials?|auth|bearer|pat)[\s=]+)`+argument(valueStart),
	before(`(?:docker|podman|nerdctl)\s+(?:run|exec|create)`)+`(?:-u|--user)[\s=]+[\w.-]+:[\w.-]+(?:\s|$)|`+
		login(`(?:^|[\s"'(])(?:-u|--user|--proxy-user)[\s=]*`, `[^\s"':\d]`),
	login(before("curl")+`(?:-[A-Za-z]*[uU]\s*|--(?:proxy-)?user[\s=]+)`, ``),
	// curl takes the address of a host or a proxy without a scheme too.
	`(`+before("curl")+`(?:--[\w-]+=)?\\?)(?:["'][^\s"'/:@]*:[^\s"'/@][^"'/@]*["']?@|[^\s"'/:@]*:[^/\s]+@)`,
	// Cookies, other headers that carry a login, and -p of database clients.
	`(`+before("curl")+`(?:-b\s*|-[A-Za-z]+b\s+|--cookie[\s=]+))`+argument(valueStart),
	`(?i)(\b(?:set-)?cookie\\?["']?:\s*)\\?["']?[^\s=;"']+=\S`,
	`(?i)((?:^|[\s"'(])(?:-H|--header)[\s=]*\\?["']?(?:\w+-)*(?:\w*(?:key|token|secret|password)|auth|session|cookie)(?:-\w+)*\s*[:=]\s*)`+argument(valueStart),
	`(`+before(`(?:mysql\w*|mariadb)`)+`-p|\bsshpass\s+-p\s*)`+argument(valueStart),
	// A longer name that ends in key, such as stripeKey or webhook_key, unless it
	// is plain in ordinary code.
	`\b(?:\w*(?i:cache|foreign|partition|primary|public|sort)(?i:_?key)`+separator+`|(\w*(?:(?i:_key)|[a-z0-9]Key)`+separator+`)`+value(valueStart)+`)`,
)

func compile(patterns ...string) []*regexp.Regexp {
	compiled := make([]*regexp.Regexp, len(patterns))
	for i, pattern := range patterns {
		compiled[i] = regexp.MustCompile(pattern)
	}
	return compiled
}

const privateKey = `(?s:-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z))`

// tokens are credentials with a form of their own, so nothing after them is a
// part of them. The credential is the group, or the whole match without one.
var tokens = compile(
	// A private key, or its start when the end is missing.
	privateKey,
	`//([^/\s:@]*:[^/\s]+)@`,
	`//([^/\s:@$"']+):@`, // an API key as the user name, without a password
	// Some HTTP services accept a key as the user name alone.
	`(?i)\bhttps?://([^/\s:@$"'?#]+)@`,
	`(?i)(?:hooks\.slack\.com/services/|discord(?:app)?\.com/api/webhooks/)([^\s"']+)`,
	`\bsk-[A-Za-z0-9_-]{8,}`,
	`\bgh[pousr]_[A-Za-z0-9]{20,}`,
	`\bgithub_pat_[A-Za-z0-9_]{20,}`,
	`\bAKIA[0-9A-Z]{16}\b`,
	`\bxox[abprs]-[A-Za-z0-9-]{10,}`,
	`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}`,
)

// span is where a credential starts and ends in a text.
type span struct{ start, end int }

// spans are the credentials in s, in order and apart from each other. Every
// pattern reads s as it is. It is linear in len(s).
func spans(s string) []span {
	var found []span
	for _, rule := range rules {
		found = apart(append(found, values(rule, s, found)...))
	}
	for _, re := range tokens {
		for _, at := range re.FindAllStringSubmatchIndex(s, -1) {
			found = append(found, span{at[len(at)-2], at[len(at)-1]})
		}
	}
	return apart(found)
}

// values are the values that rule finds outside the known spans. A known span
// goes to the end of its command, so a value that starts in one adds nothing.
func values(rule *regexp.Regexp, s string, known []span) []span {
	var found []span
	from := 0
	for _, next := range append(slices.Clip(known), span{len(s), len(s)}) {
		for from < next.start {
			label, start := findValue(rule, s[:next.start], from)
			if start < 0 {
				break
			}
			from = valueEnd(s, label, start)
			found = append(found, span{start, from})
		}
		from = max(from, next.end)
	}
	return found
}

// apart sorts spans and joins those that meet.
func apart(found []span) []span {
	slices.SortFunc(found, func(a, b span) int { return a.start - b.start })
	var joined []span
	for _, next := range found {
		if last := len(joined) - 1; last >= 0 && next.start <= joined[last].end {
			joined[last].end = max(joined[last].end, next.end)
		} else {
			joined = append(joined, next)
		}
	}
	return joined
}

// Redact masks credentials in s, mostly to the end of their line. A second pass
// can mask more, never less: a mask can take the end of a quote away, and the
// text does not say so.
func Redact(s string) string {
	var out strings.Builder
	at := 0
	for _, secret := range spans(s) {
		out.WriteString(s[at:secret.start] + Mask)
		at = secret.end
	}
	return out.String() + s[at:]
}

// Match reports whether b holds text that Redact masks. It never changes b.
func Match(b []byte) bool { return len(spans(string(b))) > 0 }

var yesOrNo = regexp.MustCompile(`^(?:true|false)(?:[\s"',;&)}\]]|$)`)

// findValue is where the first label after from starts and where its value does,
// or -1.
func findValue(rule *regexp.Regexp, s string, from int) (label, start int) {
	for {
		found := rule.FindStringSubmatchIndex(s[from:])
		if found == nil {
			return -1, -1
		}
		start := slices.Max(found[2:])
		if start >= 0 && !yesOrNo.MatchString(s[from+start:]) {
			return from + found[0], from + start
		}
		from += found[1] // a plain name, or a setting such as requirePassword=false
	}
}

// valueEnd is where the value ends that starts at start, after a label that
// starts at label. That is the end of its command: a line end after a backslash,
// in a private key or in quotes does not count, also when the quote opened before the value. What
// follows a value cannot be told from a part of it.
func valueEnd(s string, label, start int) int {
	first := true // the value has had no space yet
	for i := strings.LastIndexByte(s[:label], '\n') + 1; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			i++
			if strings.HasPrefix(s[i:], "\r\n") {
				i++
			}
		case '\n':
			if i >= start {
				return i
			}
		case '"', '\'':
			// After a letter it is an apostrophe, or the end of a quote that the
			// text does not show whole. In a value it opens a quote there too.
			if i > 0 && isWord(s[i-1]) && (i < start || !first) {
				continue
			}
			end := i + len(leadingQuote.FindString(s[i:])) - 1
			// The quote that opens the value closes none before it.
			if end > i && (i == start || end != start) {
				i = end
			}
		case '-':
			i += max(1, len(leadingKey.FindString(s[i:]))) - 1
		case ' ', '\t':
			first = first && i < start
		}
	}
	return len(s)
}

var (
	leadingQuote = regexp.MustCompile(`^` + quoted)
	leadingKey   = regexp.MustCompile(`^` + privateKey)
)

func isWord(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'
}
