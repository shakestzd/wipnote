package usage

import (
	"regexp"
	"strings"
)

// The Bash wrapper rewrites a known-noisy command to run under
// `wipnote clip --`, which keeps the full output in a file and passes the
// model only its head and tail. It decides from the command string alone, so
// PreToolUse stays a string inspection.

// ClipMarker is how a command already running under the clipper starts.
const ClipMarker = "wipnote clip --"

var (
	// Words that make output bounded, parsed by another tool, or the command
	// interactive or long-running. Any of them leaves the command alone.
	skipWords = map[string]bool{
		"-n": true, "-q": true, "--quiet": true, "--silent": true, "-c": true, "--count": true,
		"-l": true, "--files-with-matches": true, "--stat": true, "--shortstat": true,
		"--numstat": true, "--name-only": true, "--name-status": true, "--summary": true,
		"head": true, "tail": true, "wc": true,
		"-i": true, "-it": true, "--interactive": true, "--watch": true, "-w": true, "watch": true,
		"-f": true, "--follow": true, "serve": true, "dev": true, "start": true, "repl": true,
		"--json": true, "--porcelain": true, "-z": true, "--null": true, "-print0": true, "--print0": true,
		"less": true, "more": true, "vim": true, "vi": true, "nano": true, "top": true, "htop": true,
		"ssh": true, "sudo": true, "nohup": true, "disown": true, "setsid": true,
	}
	// First words that change the calling shell's state; running them in a
	// child shell would lose that change.
	stateWords = map[string]bool{
		"cd": true, "export": true, "source": true, ".": true, "pushd": true, "popd": true,
		"alias": true, "unalias": true, "unset": true, "set": true, "eval": true, "exec": true,
		"ulimit": true, "umask": true, "shopt": true, "trap": true, "declare": true, "typeset": true,
	}
	boundedFlag = regexp.MustCompile(`^(-\d+|-n\d+|--max-count(=.*)?|--format=json|--output=json|--max-count=\d+)$`)
	envAssign   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	safeRedirs  = strings.NewReplacer("2>&1", " ", ">&2", " ", "1>&2", " ", "2>/dev/null", " ", "&>/dev/null", " ", ">/dev/null", " ")
	segmentSep  = regexp.MustCompile(`&&|\|\||;`)
)

// ShouldClip reports whether cmd is a known-noisy command the wrapper should
// run under the clipper, and which allowlisted prefix matched.
//
// Every segment of a chain (&&, ||, ;) must be on the allowlist. Claude Code
// checks deny and ask rules per subcommand against the rewritten command, and
// the rewrite hides the chain inside one quoted argument, so a segment off
// the list (`go test ./... && rm -rf build`) would slip past a `Bash(rm:*)`
// deny rule. Command substitution and subshells are left alone for the same
// reason.
func ShouldClip(cmd string, prefixes []string) (string, bool) {
	c := strings.TrimSpace(cmd)
	if c == "" || strings.Contains(c, ClipMarker) || strings.ContainsAny(c, "\n`") || strings.Contains(c, "<<") {
		return "", false
	}
	if strings.Contains(c, "$(") || strings.Contains(c, "<(") || strings.Contains(c, ">(") {
		return "", false
	}
	if backgrounded(c) || pipes(c) || redirectsStdout(c) {
		return "", false
	}
	matched := ""
	for _, seg := range segmentSep.Split(c, -1) {
		words := commandWords(seg)
		if len(words) == 0 {
			return "", false // an empty segment (`a ;; b`, a trailing `;`) is not a plain chain
		}
		if stateWords[words[0]] || words[0] == "(" || words[0] == "{" || strings.HasPrefix(words[0], "(") || strings.HasPrefix(words[0], "{") {
			return "", false
		}
		for _, w := range words {
			if skipWords[w] || boundedFlag.MatchString(w) {
				return "", false
			}
		}
		p := matchPrefix(words, prefixes)
		if p == "" {
			return "", false
		}
		if matched == "" {
			matched = p
		}
	}
	return matched, matched != ""
}

// Segments returns the commands of a chain, without leading VAR=value
// assignments, for checking each against permission rules.
func Segments(cmd string) []string {
	var out []string
	for _, seg := range segmentSep.Split(strings.TrimSpace(cmd), -1) {
		if words := commandWords(seg); len(words) > 0 {
			out = append(out, strings.Join(words, " "))
		}
	}
	return out
}

// WrapCommand returns cmd rewritten to run under the clipper.
func WrapCommand(cmd string) string {
	return ClipMarker + " " + ShellQuote(strings.TrimSpace(cmd))
}

// ShellQuote quotes s as one POSIX shell word.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// commandWords splits a segment into words, dropping leading VAR=value
// assignments and a leading `time`.
func commandWords(seg string) []string {
	words := strings.Fields(seg)
	for len(words) > 0 && (envAssign.MatchString(words[0]) || words[0] == "time") {
		words = words[1:]
	}
	return words
}

func matchPrefix(words []string, prefixes []string) string {
	joined := strings.Join(words, " ")
	for _, p := range prefixes {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if joined == p || strings.HasPrefix(joined, p+" ") {
			return p
		}
	}
	return ""
}

func backgrounded(c string) bool {
	t := strings.TrimSpace(strings.ReplaceAll(c, "&&", "  "))
	t = safeRedirs.Replace(t)
	return strings.Contains(t, "&")
}

func pipes(c string) bool {
	return strings.Contains(strings.ReplaceAll(c, "||", "  "), "|")
}

func redirectsStdout(c string) bool {
	return strings.Contains(safeRedirs.Replace(c), ">")
}
