package hooks

import "strings"

type commitShellSegment struct {
	text          string
	substitutions []string
	background    bool
	listEnd       bool
}

type shellSubstitution struct {
	at      int
	command string
}

// splitCommitShellSegments keeps substitutions with the segment that runs them.
func splitCommitShellSegments(cmd string) []commitShellSegment {
	cmd = dropContinuationsAndComments(cmd)
	outer, substitutions := maskCommandSubstitutions(cmd)
	var parts []commitShellSegment
	start, nextSub := 0, 0
	appendPart := func(end int, background, listEnd bool) {
		part := commitShellSegment{text: outer[start:end], background: background, listEnd: listEnd}
		for nextSub < len(substitutions) && substitutions[nextSub].at < end {
			part.substitutions = append(part.substitutions, substitutions[nextSub].command)
			nextSub++
		}
		parts = append(parts, part)
	}
	var quote byte
	for i := 0; i < len(outer); i++ {
		c := outer[i]
		if quote != 0 {
			if quote == '"' && c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			i++
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if found, skip, background, listEnd := shellSegmentEnd(outer, i); found {
			appendPart(i, background, listEnd)
			i += skip
			start = i + 1
		}
	}
	appendPart(len(outer), false, true)
	return parts
}

func shellSegmentEnd(cmd string, i int) (found bool, skip int, background, listEnd bool) {
	switch cmd[i] {
	case ';', '\n':
		return true, 0, false, true
	case '|':
		if i+1 < len(cmd) && cmd[i+1] == '|' {
			return true, 1, false, false
		}
		return true, 0, false, false
	case '&':
		if i+1 < len(cmd) && cmd[i+1] == '&' {
			return true, 1, false, false
		}
		if !isRedirectionAmpersand(cmd, i) {
			return true, 0, true, true
		}
	}
	return false, 0, false, false
}

// dropContinuationsAndComments removes what the shell never passes on, so that
// a comment after a command is not read as its arguments.
func dropContinuationsAndComments(cmd string) string {
	var out strings.Builder
	var quote byte
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if quote == 0 && c == '#' && shellWordStartsAt(cmd, i) {
			i = lineEnd(cmd, i) - 1
			continue
		}
		if c == '\\' && quote != '\'' && i+1 < len(cmd) {
			if cmd[i+1] == '\n' {
				i++
				continue
			}
			out.WriteByte(c)
			out.WriteByte(cmd[i+1])
			i++
			continue
		}
		out.WriteByte(c)
		if quote != 0 {
			if c == quote {
				quote = 0
			}
		} else if c == '\'' || c == '"' {
			quote = c
		}
	}
	return out.String()
}

func shellWordStartsAt(cmd string, i int) bool {
	return i == 0 || strings.ContainsRune(" \t\r\n;|&()<>", rune(cmd[i-1]))
}

func lineEnd(cmd string, start int) int {
	if end := strings.IndexByte(cmd[start:], '\n'); end >= 0 {
		return start + end
	}
	return len(cmd)
}

func isRedirectionAmpersand(cmd string, i int) bool {
	return i+1 < len(cmd) && cmd[i+1] == '>' || i > 0 && cmd[i-1] == '>'
}

// maskCommandSubstitutions leaves one unknown word in place of each result.
func maskCommandSubstitutions(cmd string) (string, []shellSubstitution) {
	var outer strings.Builder
	var substitutions []shellSubstitution
	start := 0
	var quote byte
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if quote == '\'' {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			i++
			continue
		}
		if quote == 0 && c == '#' && shellWordStartsAt(cmd, i) {
			i = lineEnd(cmd, i) - 1
			continue
		}
		if c == '\'' && quote == 0 || c == '"' {
			if quote == c {
				quote = 0
			} else if quote == 0 {
				quote = c
			}
			continue
		}
		end, contentStart := -1, 0
		if c == '$' && i+1 < len(cmd) && cmd[i+1] == '(' {
			contentStart, end = i+2, commandSubstitutionEnd(cmd, i+2)
		} else if c == '`' {
			contentStart, end = i+1, backtickSubstitutionEnd(cmd, i+1)
		}
		if end < 0 {
			continue
		}
		outer.WriteString(cmd[start:i])
		substitutions = append(substitutions, shellSubstitution{at: outer.Len(), command: cmd[contentStart:end]})
		outer.WriteString("$_")
		i, start = end, end+1
	}
	outer.WriteString(cmd[start:])
	return outer.String(), substitutions
}

func commandSubstitutionEnd(cmd string, start int) int {
	depth := 1
	var quote byte
	for i := start; i < len(cmd); i++ {
		c := cmd[i]
		if quote == '\'' {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			i++
		} else if quote == 0 && c == '#' && shellWordStartsAt(cmd, i) {
			i = lineEnd(cmd, i) - 1
		} else if c == '\'' || c == '"' {
			if quote == c {
				quote = 0
			} else if quote == 0 {
				quote = c
			}
		} else if quote == 0 && c == '(' {
			depth++
		} else if quote == 0 && c == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func backtickSubstitutionEnd(cmd string, start int) int {
	var quote byte
	for i := start; i < len(cmd); i++ {
		if cmd[i] == '\\' && quote != '\'' {
			i++
		} else if quote == 0 && cmd[i] == '#' && shellWordStartsAt(cmd, i) {
			i = lineEnd(cmd, i) - 1
		} else if quote == 0 && (cmd[i] == '\'' || cmd[i] == '"') {
			quote = cmd[i]
		} else if quote != 0 && cmd[i] == quote {
			quote = 0
		} else if quote == 0 && cmd[i] == '`' {
			return i
		}
	}
	return -1
}
