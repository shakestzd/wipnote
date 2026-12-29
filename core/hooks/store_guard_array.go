package hooks

import "strings"

// scanArray reads "( … )" after "name=". Its words are data, but substitutions
// inside it do run. When an array never closes, the outermost one is read again
// with every array as a group, so malformed input is read twice at most.
func (s *shellScanner) scanArray(b *shellCommandBuilder) {
	if s.unclosedArray {
		s.finish(b, "(")
		s.scanGroup()
		return
	}
	start := *s
	s.inArray = true
	values := &shellCommandBuilder{}
	closed := s.scanArrayWords(values)
	s.inArray = start.inArray
	if !closed {
		if !start.inArray {
			*s = start
			s.unclosedArray = true
			s.scanArray(b)
		}
		return
	}
	values.endWord()
	if strings.Contains(strings.Join(values.cmd.words, " "), substitutionMark) {
		b.writeOutput(unknownText)
	}
}

// scanArrayWords reads up to the ")" that closes the array and reports whether
// there is one. A ")" inside "${ … }" or a pattern such as "@(a|b)" is text.
func (s *shellScanner) scanArrayWords(values *shellCommandBuilder) bool {
	var closers []byte // what closes each open "${" and "("
	s.pos++
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		switch {
		case len(closers) > 0 && c == closers[len(closers)-1]:
			closers = closers[:len(closers)-1]
			s.scanWordPart(values)
		case c == ')' && len(closers) == 0:
			s.pos++
			return true
		case c == ' ', c == '\t', c == '\r', c == '\n':
			s.pos++
			values.endWord()
		case c == '#' && !values.inWord:
			s.skipComment()
		case s.at("<("), s.at(">("):
			s.pos++
			s.scanGroup()
			values.write(substitutionMark)
		case s.at("${"):
			closers = append(closers, '}')
			s.pos += 2
			values.write("${")
		case c == '(':
			closers = append(closers, ')')
			s.scanWordPart(values)
		default:
			s.scanWordPart(values)
		}
	}
	return false
}
