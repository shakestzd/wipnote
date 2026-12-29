package hooks

import (
	"slices"
	"strings"
)

// The guards judge the words of a command, where a substitution is a mark. A
// check of a commit message needs the message itself, so each word has a second
// form: a cat of a here-document is written out in it, and unknownText stands
// where only a run of the line shows the text.

// unknownText is a byte that no word of a shell can hold.
const unknownText = "\x00"

func knownText(text string) bool { return !strings.Contains(text, unknownText) }

// writeOutput adds a substitution to the word being read. text is what it prints.
func (b *shellCommandBuilder) writeOutput(text string) {
	b.word.WriteString(substitutionMark)
	b.text.WriteString(text)
	b.inWord = true
}

// scanPlain reads one byte that no quote or escape covers. A $ that names a
// variable makes the text unknown.
func (s *shellScanner) scanPlain(b *shellCommandBuilder) {
	c := s.src[s.pos]
	s.pos++
	if c == '$' && s.pos < len(s.src) && isVariableStart(s.src[s.pos]) {
		b.text.WriteString(unknownText)
	}
	b.write(string([]byte{c}))
}

func isVariableStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_{@*#?!$-", c) >= 0
}

// addWord ends a word that is not the target of a redirect. A word such as if or
// ! that is quoted, or comes after an assignment, is the name of a command, and
// the assignments before it are for that command.
func (b *shellCommandBuilder) addWord() {
	word, text := b.word.String(), b.text.String()
	reserved := slices.Contains(shellPrefixWords, word)
	b.cmd.words = append(b.cmd.words, word)
	b.cmd.texts = append(b.cmd.texts, text)
	switch {
	case b.assigns && !b.named:
		b.cmd.assigned = append(b.cmd.assigned, text)
	case !b.named && reserved && (b.settled || len(b.cmd.assigned) > 0):
		b.named, b.cmd.assigned = true, nil
	case !reserved:
		b.named = true
	}
}

func (b *shellCommandBuilder) dropWord() {
	b.word.Reset()
	b.text.Reset()
	b.inWord, b.settled, b.assigns = false, false, false
}

// heredocText is the text of a here-document. The shell expands one whose
// delimiter is not quoted.
func heredocText(body string, quoted bool) string {
	if !quoted && strings.ContainsAny(body, "$`\\") {
		return unknownText
	}
	return body
}

// printedText is what the commands of a substitution print when they are one
// cat of a here-document, the usual way to write a long message.
func printedText(commands []shellSimpleCommand) string {
	if len(commands) != 1 {
		return unknownText
	}
	c := commands[0]
	if c.stdin == nil || len(c.reads)+len(c.writes) > 0 || !slices.Equal(c.words, []string{"cat"}) && !slices.Equal(c.words, []string{"cat", "-"}) {
		return unknownText
	}
	return strings.TrimRight(*c.stdin, "\n")
}
