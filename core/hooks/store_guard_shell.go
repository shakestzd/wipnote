package hooks

import (
	"strings"
)

// Shell reading for the store guard: it turns a command line into the simple
// commands the shell would run, so the guard judges words and redirect targets
// and never raw text (bug-f6bf6761). It knows quotes, escapes, comments, line
// continuations, heredocs, groups and command substitution, and it follows the
// shell from folder to folder. It does not expand variables or globs, or read a
// script file.

// shellSimpleCommand is one command: its words with quotes removed, the targets
// of its output and input redirects, and the folders it may run in. The 1 of 2>&1
// is listed like a file.
type shellSimpleCommand struct {
	words  []string
	writes []string
	reads  []string
	dirs   []string
	// texts are the words as a reader of their text needs them (shell_texts.go),
	// assigned are those of the assignments in front of the command, and stdin is
	// the text of its here-document, or nil.
	texts    []string
	assigned []string
	stdin    *string
}

// substitutionMark stands in for the unknown output of a command substitution.
const substitutionMark = "$()"

// parseShellCommands returns every simple command in src, including those
// inside groups and substitutions. Malformed input yields what was readable.
// The shell starts in one of cwds, which only a caller that reads dirs has to give.
func parseShellCommands(src string, cwds ...string) []shellSimpleCommand {
	var at shellFolders
	for _, cwd := range cwds {
		at = append(at, shellPlace{dir: cwd})
	}
	s := &shellScanner{src: src, walk: newShellWalk(at)}
	return s.scanAll()
}

type shellHeredoc struct {
	delim     string
	quoted    bool // the shell does not expand the body
	stripTabs bool
	text      *string // where its body goes, for the command that reads it
}

// maxShellNesting is how many open groups and substitutions the scanner
// follows. What is inside a deeper one is read as part of the level above it,
// so nesting does not multiply the scan.
const maxShellNesting = 32

type shellScanner struct {
	src           string
	pos           int
	depth         int
	walk          shellWalk
	commands      []shellSimpleCommand
	heredocs      []shellHeredoc // opened on the current line; bodies follow it
	inArray       bool
	unclosedArray bool // an array ran to the end of input without its ")"
}

func (s *shellScanner) scanAll() []shellSimpleCommand {
	for s.pos < len(s.src) {
		s.scanList() // returns early on a stray ")"
	}
	return s.commands
}

// scanList reads commands up to the end of input or an unmatched ")".
//
// wipnote:size-ok: one switch on the next character, with one short case per shell token.
func (s *shellScanner) scanList() {
	b := &shellCommandBuilder{}
	for s.pos < len(s.src) {
		switch s.src[s.pos] {
		case ' ', '\t', '\r':
			s.pos++
			b.endWord()
		case '\n':
			s.pos++
			s.finish(b, "\n")
			s.skipHeredocBodies()
		case ';':
			s.pos++
			s.finish(b, ";")
		case '|', '&':
			if s.at("&>") {
				b.endWord()
				s.pos++
				continue
			}
			op := s.operator()
			s.pos += len(op)
			s.finish(b, op)
		case '(':
			if b.isArrayAssignment() {
				s.scanArray(b)
			} else {
				s.finish(b, "(")
				s.scanGroup()
				s.walk.group = true
			}
		case ')':
			s.pos++
			s.finish(b, ")")
			return
		case '<':
			s.scanInputRedirect(b)
		case '>':
			s.scanOutputRedirect(b)
		case '#':
			if b.inWord {
				s.scanWordPart(b)
			} else {
				s.skipComment()
			}
		default:
			s.scanWordPart(b)
		}
	}
	s.finish(b, "")
}

// finish ends the command being read at the operator op, which is "" at the end
// of the input.
func (s *shellScanner) finish(b *shellCommandBuilder, op string) {
	b.endWord()
	dirs := s.walk.next(b.cmd.words, op)
	if len(b.cmd.words)+len(b.cmd.writes)+len(b.cmd.reads) > 0 {
		b.cmd.dirs = dirs
		s.commands = append(s.commands, b.cmd)
	}
	*b = shellCommandBuilder{}
}

// operator returns the "|", "||", "|&", "&" or "&&" at the unread input.
func (s *shellScanner) operator() string {
	for _, op := range []string{"&&", "||", "|&"} {
		if s.at(op) {
			return op
		}
	}
	return s.src[s.pos : s.pos+1]
}

// at reports whether the unread input starts with prefix.
func (s *shellScanner) at(prefix string) bool {
	return strings.HasPrefix(s.src[s.pos:], prefix)
}

// scanGroup reads "( … )" or an arithmetic "(( … ))", starting at the "(".
func (s *shellScanner) scanGroup() {
	if s.depth >= maxShellNesting {
		s.pos++
		return
	}
	s.depth++
	// Bodies of heredocs opened before this group follow it, not its first line.
	outer := s.heredocs
	s.heredocs = nil
	walk := s.walk // a subshell leaves the shell where it was
	s.walk = walk.subshell()
	defer func() {
		s.depth--
		s.walk = walk
		s.heredocs = append(outer, s.heredocs...)
	}()
	if end := arithmeticEnd(s.src, s.pos); end > 0 {
		s.scanExpansions(s.src[s.pos:end])
		s.pos = end
		return
	}
	s.pos++
	s.scanList()
}

// scanExpansions reads the command substitutions in text that the shell
// expands but does not run: arithmetic and the body of an unquoted heredoc.
func (s *shellScanner) scanExpansions(text string) {
	inner := &shellScanner{src: text, depth: s.depth, walk: s.walk.subshell(), unclosedArray: s.unclosedArray}
	discard := &shellCommandBuilder{}
	for inner.pos < len(text) {
		switch {
		case inner.at(`\`):
			inner.scanEscape(discard, "")
		case inner.at("$("):
			inner.scanSubstitution(discard)
		case inner.at("`"):
			inner.scanBackticks(discard)
		default:
			inner.pos++
		}
	}
	s.unclosedArray = inner.unclosedArray
	s.commands = append(s.commands, inner.commands...)
}

func (s *shellScanner) skipComment() {
	if n := strings.IndexByte(s.src[s.pos:], '\n'); n >= 0 {
		s.pos += n
		return
	}
	s.pos = len(s.src)
}

// scanInputRedirect reads "<file", "<&n", "<<EOF", "<<<word" or "<(cmd)".
// None of them writes. The operand is kept as read, a "<<<" word included.
func (s *shellScanner) scanInputRedirect(b *shellCommandBuilder) {
	switch {
	case s.at("<<<"):
		s.pos += 3
	case s.at("<<"):
		s.pos += 2
		b.endFDPrefix()
		s.scanHeredocStart(b)
		return
	case s.at("<("):
		s.pos++
		s.scanGroup()
		b.writeOutput(unknownText)
		return
	case s.at("<&"):
		s.pos += 2
	default:
		s.pos++
	}
	b.endFDPrefix()
	b.next = operandRead
}

// scanOutputRedirect reads ">file", ">>file", ">|file", ">&n" or ">(cmd)".
func (s *shellScanner) scanOutputRedirect(b *shellCommandBuilder) {
	if s.at(">(") {
		s.pos++
		s.scanGroup()
		b.writeOutput(unknownText)
		return
	}
	b.endFDPrefix()
	s.pos++
	if s.at(">") || s.at("|") || s.at("&") {
		s.pos++
	}
	b.next = operandWritten
}

func (s *shellScanner) scanHeredocStart(b *shellCommandBuilder) {
	doc := shellHeredoc{text: new(string)}
	if s.at("-") {
		doc.stripTabs = true
		s.pos++
	}
	for s.at(" ") || s.at("\t") {
		s.pos++
	}
	delim := &shellCommandBuilder{}
	start := s.pos
	for s.pos < len(s.src) && !strings.ContainsRune(" \t\r\n;|&<>()", rune(s.src[s.pos])) {
		s.scanWordPart(delim)
	}
	if delim.inWord {
		doc.delim = delim.word.String()
		doc.quoted = strings.ContainsAny(s.src[start:s.pos], `'"\`)
		s.heredocs = append(s.heredocs, doc)
		b.cmd.stdin = doc.text
	}
}

// skipHeredocBodies passes the bodies of the heredocs opened on the line that
// just ended. A body with no terminator runs to the end, as in the shell.
func (s *shellScanner) skipHeredocBodies() {
	for _, doc := range s.heredocs {
		start, end := s.pos, len(s.src)
		for s.pos < len(s.src) {
			lineStart := s.pos
			line, _, _ := strings.Cut(s.src[s.pos:], "\n")
			s.pos = min(s.pos+len(line)+1, len(s.src))
			line = strings.TrimSuffix(line, "\r")
			if doc.stripTabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == doc.delim {
				end = lineStart
				break
			}
		}
		*doc.text = heredocText(s.src[start:end], doc.quoted)
		if !doc.quoted {
			s.scanExpansions(s.src[start:end])
		}
	}
	s.heredocs = nil
}

// scanWordPart reads one quoted span, escape, substitution or plain byte.
func (s *shellScanner) scanWordPart(b *shellCommandBuilder) {
	switch c := s.src[s.pos]; {
	case c == '\\':
		s.scanEscape(b, "")
	case c == '\'':
		s.pos++
		body, _, _ := strings.Cut(s.src[s.pos:], "'")
		b.write(body)
		s.pos = min(s.pos+len(body)+1, len(s.src))
	case c == '"':
		s.scanDoubleQuoted(b)
	case s.at("$'"):
		s.pos += 2
		s.scanANSIQuoted(b)
	case s.at("$("):
		s.scanSubstitution(b)
	case c == '`':
		s.scanBackticks(b)
	default:
		if !b.assigns && strings.IndexByte("*?[{", c) >= 0 {
			b.text.WriteString(unknownText) // the shell expands a pattern
		}
		if s.scanPlain(b); c != '=' {
			return
		}
		b.assigns = b.assigns || !b.settled && shellAssignment.MatchString(b.word.String())
	}
	b.settled = true
}

// scanEscape reads a backslash. Inside double quotes it only escapes the bytes
// in special and is kept before any other byte. A line continuation is dropped.
func (s *shellScanner) scanEscape(b *shellCommandBuilder, special string) {
	s.pos++
	if s.pos >= len(s.src) {
		return
	}
	c := s.src[s.pos]
	s.pos++
	if c == '\n' {
		return
	}
	if special != "" && strings.IndexByte(special, c) < 0 {
		b.write(`\`)
	}
	b.write(string([]byte{c}))
}

func (s *shellScanner) scanDoubleQuoted(b *shellCommandBuilder) {
	b.write("") // "" is a word too
	s.pos++
	for s.pos < len(s.src) {
		switch c := s.src[s.pos]; {
		case c == '"':
			s.pos++
			return
		case c == '\\':
			s.scanEscape(b, "\"\\$`")
		case s.at("$("):
			s.scanSubstitution(b)
		case c == '`':
			s.scanBackticks(b)
		default:
			s.scanPlain(b)
		}
	}
}

func (s *shellScanner) scanANSIQuoted(b *shellCommandBuilder) {
	b.write("")
	for s.pos < len(s.src) {
		switch c := s.src[s.pos]; c {
		case '\'':
			s.pos++
			return
		case '\\':
			b.text.WriteString(unknownText) // \n and the like are not read here
			s.scanEscape(b, "")
		default:
			s.pos++
			b.write(string([]byte{c}))
		}
	}
}

// scanSubstitution reads "$( … )" or "$(( … ))", starting at the "$".
func (s *shellScanner) scanSubstitution(b *shellCommandBuilder) {
	s.pos++
	before := len(s.commands)
	s.scanGroup()
	b.writeOutput(printedText(s.commands[before:]))
}

func (s *shellScanner) scanBackticks(b *shellCommandBuilder) {
	s.pos++
	start := s.pos
	for s.pos < len(s.src) && s.src[s.pos] != '`' {
		if s.src[s.pos] == '\\' {
			s.pos++
		}
		s.pos++
	}
	end := min(s.pos, len(s.src))
	s.pos = min(end+1, len(s.src))
	inner := &shellScanner{src: s.src[start:end], walk: s.walk.subshell()}
	s.commands = append(s.commands, inner.scanAll()...)
	b.writeOutput(unknownText)
}

// maxArithmetic is how far arithmeticEnd looks for the end of an expression, so
// that many unclosed ones do not each read the rest of the input.
const maxArithmetic = 4096

// arithmeticEnd returns the index after the "))" that closes an arithmetic
// "((" at start, or 0 when the text there is not arithmetic.
func arithmeticEnd(src string, start int) int {
	if !strings.HasPrefix(src[start:], "((") {
		return 0
	}
	depth := 2
	for i := start + 2; i < min(len(src), start+maxArithmetic); i++ {
		switch src[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 1 {
				if strings.HasPrefix(src[i+1:], ")") {
					return i + 2
				}
				return 0 // "((a); b)" is a nested group
			}
		}
	}
	return 0
}

// shellOperand says what the word being read is for.
type shellOperand int

const (
	operandWord shellOperand = iota
	operandWritten
	operandRead
)

type shellCommandBuilder struct {
	cmd     shellSimpleCommand
	word    strings.Builder
	text    strings.Builder // the word for shellSimpleCommand.texts
	inWord  bool
	settled bool // a quote, an escape, a substitution or a = was read, so assigns stays
	assigns bool // the word is an assignment, whose name and = are bare
	named   bool // the name of the command was read
	next    shellOperand
}

func (b *shellCommandBuilder) write(text string) {
	b.word.WriteString(text)
	b.text.WriteString(text)
	b.inWord = true
}

func (b *shellCommandBuilder) isArrayAssignment() bool {
	return b.inWord && shellAssignment.MatchString(b.word.String()) && strings.HasSuffix(b.word.String(), "=")
}

func (b *shellCommandBuilder) endWord() {
	if !b.inWord {
		return
	}
	switch b.next {
	case operandWord:
		b.addWord()
	case operandWritten:
		b.cmd.writes = append(b.cmd.writes, b.word.String())
	case operandRead:
		b.cmd.reads = append(b.cmd.reads, b.word.String())
	}
	b.dropWord()
	b.next = operandWord
}

// endFDPrefix ends the word before a redirect, dropping it when it is the
// file descriptor of that redirect ("2" in "2>file").
func (b *shellCommandBuilder) endFDPrefix() {
	if b.inWord && strings.Trim(b.word.String(), "0123456789") == "" {
		b.dropWord()
	}
	b.endWord()
}
